package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const actionRemoved = "removed"

type uninstallPlan struct {
	// home is where removeEmptyFolders stops.
	home            string
	edits           []fileEdit
	emptiedFiles    []string
	backups         []string
	installedSkills []target.Action
	skillsFolders   []string
	dataFolder      string
	keptProjects    []string
	missingProjects []string
	unpublished     []string
}

func (a *app) uninstallCmd() *cobra.Command {
	var dryRun, yes, force bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove everything skl added to this machine",
		Long: "Removes the hooks, the CLAUDE.md note, every skill skl installed, the backups and ~/.skilllab.\n" +
			"It shows the full list and asks first. It stops if you have skill changes that aren't published.\n\n" +
			"It keeps your own hooks, settings and skills, each project's " + config.ProjectFile + ", and your skills repo on GitHub.",
		Example:           "  skl uninstall --dry-run\n  skl uninstall",
		Args:              cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error { return a.findFolders() },
		RunE: func(*cobra.Command, []string) error {
			return a.uninstall(dryRun, yes, force)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be removed, and change nothing")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	cmd.Flags().BoolVar(&force, "force", false, "also delete skill changes that aren't published")
	return cmd
}

func (a *app) uninstall(dryRun, yes, force bool) error {
	plan, err := a.planUninstall()
	if err != nil {
		return err
	}
	atRisk := strings.Join(plan.unpublished, "\n  ")
	if atRisk != "" && !force && !dryRun {
		return fmt.Errorf("nothing was removed, because these changes would be lost:\n  %s\npublish them with skl push, copy them somewhere else, or delete them with --force", atRisk)
	}
	changes := plan.changes()
	if atRisk != "" && !a.json {
		warning := "These unpublished changes will be lost"
		if !force {
			warning = "skl uninstall will stop, because these changes exist only on this machine"
		}
		a.printf("%s:\n  %s\n\n", warning, atRisk)
	}
	if dryRun {
		a.reportUninstall(plan, withActionPrefix(changes, "would be "), true)
		return nil
	}
	confirmed, err := a.confirmChanges(changes, yes)
	if err != nil {
		return err
	}
	if !confirmed {
		a.printf("Nothing removed.\n")
		return nil
	}
	if !yes {
		if latest, err := a.planUninstall(); err != nil {
			return err
		} else if !reflect.DeepEqual(latest, plan) {
			return errors.New("nothing was removed, because files changed while skl waited for your answer; run skl uninstall again")
		}
	}
	if err := plan.apply(); err != nil {
		return fmt.Errorf("stopped before everything was removed; fix this and run skl uninstall again: %w", err)
	}
	for i := range changes {
		changes[i].Diff = ""
	}
	a.reportUninstall(plan, changes, false)
	return nil
}

func (a *app) planUninstall() (*uninstallPlan, error) {
	plan := &uninstallPlan{home: a.home}
	if err := a.planFileCleanup(plan); err != nil {
		return nil, err
	}
	if err := a.planSkillRemovals(plan); err != nil {
		return nil, err
	}
	dataFolder := filepath.Join(a.home, ".skilllab")
	if !fileio.Exists(dataFolder) {
		return plan, nil
	}
	plan.dataFolder = dataFolder
	unpublished, err := a.unpublishedLibraryChanges(dataFolder)
	plan.unpublished = append(plan.unpublished, unpublished...)
	return plan, err
}

func (a *app) planFileCleanup(plan *uninstallPlan) error {
	for _, dir := range a.withDefaultFolder(target.ClaudeDir(a.home), ".claude") {
		settingsPath, notePath := claudeFilePaths(dir)
		if err := plan.cleanFile(settingsPath, agentcfg.ClaudeSettings.RemoveSessionHook); err != nil {
			return err
		}
		if err := plan.cleanFile(notePath, removeNote); err != nil {
			return err
		}
	}
	for _, dir := range a.withDefaultFolder(target.CodexDir(a.home), ".codex") {
		if err := plan.cleanFile(filepath.Join(dir, "hooks.json"), removeCodexHooks); err != nil {
			return err
		}
	}
	if err := plan.cleanFile(filepath.Join(a.home, ".cursor", "hooks.json"), agentcfg.CursorHooks.RemoveSessionHook); err != nil {
		return err
	}
	for _, dir := range a.withDefaultFolder(target.QwenDir(a.home), ".qwen") {
		if err := plan.cleanFile(filepath.Join(dir, "settings.json"), agentcfg.QwenSettings.RemoveSessionHook); err != nil {
			return err
		}
	}
	if err := plan.cleanFile(filepath.Join(a.home, ".factory", "hooks.json"), agentcfg.DroidHooks.RemoveSessionHook); err != nil {
		return err
	}
	for _, dir := range a.withDefaultFolder(target.KimiDir(a.home), ".kimi-code") {
		if err := plan.cleanFile(filepath.Join(dir, "config.toml"), agentcfg.KimiConfig.RemoveSessionHook); err != nil {
			return err
		}
	}
	return plan.cleanFile(filepath.Join(target.AntigravityConfigDir(a.home), "hooks.json"), agentcfg.AntigravityHooks.RemoveSessionHook)
}

// removeCodexHooks takes out both of skl's Codex hooks: the session hook and
// the opt-in prompt hook.
func removeCodexHooks(content []byte) ([]byte, error) {
	content, err := agentcfg.CodexHooks.RemoveSessionHook(content)
	if err != nil {
		return nil, err
	}
	return agentcfg.CodexPromptHooks.RemoveSessionHook(content)
}

func (a *app) withDefaultFolder(current, defaultName string) []string {
	return slices.Compact([]string{current, filepath.Join(a.home, defaultName)})
}

func (p *uninstallPlan) cleanFile(path string, removeOurs func([]byte) ([]byte, error)) error {
	backupPath := path + backupSuffix
	hasBackup := fileio.Exists(backupPath)
	if hasBackup {
		p.backups = append(p.backups, backupPath)
	}
	content, err := readFileIfExists(path)
	if err != nil || !bytes.Contains(content, []byte("skl")) {
		return err
	}
	edit, err := planEdit(path, removeOurs)
	if err != nil || edit.action() == actionUnchanged {
		return err
	}
	if !hasBackup && isFileNotLink(path) && isEmptyFile(path, edit.newContent) {
		p.emptiedFiles = append(p.emptiedFiles, path)
		return nil
	}
	p.edits = append(p.edits, edit)
	return nil
}

func isEmptyFile(path string, content []byte) bool {
	return len(bytes.TrimSpace(content)) == 0 || filepath.Ext(path) == ".json" && agentcfg.IsEmpty(content)
}

func (a *app) planSkillRemovals(plan *uninstallPlan) error {
	folders, err := target.Folders(a.home, true, nil, nil)
	if err != nil {
		return err
	}
	for _, agent := range target.Agents() {
		plan.skillsFolders = append(plan.skillsFolders, target.SkillsPath(a.home, true, agent))
	}
	defaultClaude := target.SkillsPath(a.home, false, target.ClaudeCode)
	plan.skillsFolders = append(plan.skillsFolders, defaultClaude)
	if resolved, err := filepath.EvalSymlinks(defaultClaude); err == nil {
		folders = append(folders, &target.Folder{Path: resolved, Agents: []string{target.ClaudeCode}})
	}
	projects, err := a.projectsToClean(plan)
	if err != nil {
		return err
	}
	for _, root := range projects {
		projectFolders, err := target.Folders(root, false, nil, nil)
		if err != nil {
			return err
		}
		folders = append(folders, projectFolders...)
		for _, agent := range target.Agents() {
			plan.skillsFolders = append(plan.skillsFolders, target.SkillsPath(root, false, agent))
		}
	}

	seen := map[string]bool{}
	folders = slices.DeleteFunc(folders, func(folder *target.Folder) bool {
		alreadySeen := seen[folder.Path]
		seen[folder.Path] = true
		return alreadySeen
	})
	plan.installedSkills, err = target.Plan(folders, nil, true)
	if err != nil {
		return err
	}
	safeRemovals, err := target.Plan(folders, nil, false)
	for _, edited := range conflictsIn(safeRemovals) {
		plan.unpublished = append(plan.unpublished, a.shortPath(edited.Path)+" (edited after it was installed; to publish it, run skl import --force, skl push and then skl sync)")
	}
	return err
}

func (a *app) projectsToClean(plan *uninstallPlan) ([]string, error) {
	known, err := config.LoadKnownProjects(a.home)
	if err != nil {
		return nil, err
	}
	var projects []string
	for _, root := range known {
		if unmoved, err := isUnmovedFolder(root); err != nil {
			return nil, err
		} else if !unmoved {
			plan.missingProjects = append(plan.missingProjects, root)
			continue
		}
		projects = append(projects, root)
	}
	if current, err := config.FindProject(a.cwd, a.home); err == nil && !slices.Contains(projects, current) {
		projects = append(projects, current)
	}
	for _, root := range projects {
		if projectFile := filepath.Join(root, config.ProjectFile); fileio.Exists(projectFile) {
			plan.keptProjects = append(plan.keptProjects, projectFile)
		}
	}
	return projects, nil
}

func (a *app) unpublishedLibraryChanges(dataFolder string) ([]string, error) {
	if !isFolderNotLink(dataFolder) {
		return nil, nil
	}
	var unpublished []string
	err := filepath.WalkDir(dataFolder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			if !isDataFile(dataFolder, path) {
				unpublished = append(unpublished, withoutControlCharacters(a.shortPath(path))+" (skl doesn't track this file)")
			}
			return nil
		}
		if !fileio.Exists(filepath.Join(path, ".git")) {
			return nil
		}
		changes, err := a.git().UnpublishedChanges(path)
		if err != nil {
			changes = []string{"couldn't check for unpublished changes: " + err.Error()}
		}
		for _, change := range changes {
			unpublished = append(unpublished, a.shortPath(path)+": "+withoutControlCharacters(change))
		}
		return filepath.SkipDir
	})
	return unpublished, err
}

func isDataFile(dataFolder, path string) bool {
	name := filepath.Base(path)
	isConfig := filepath.Dir(path) == dataFolder && (name == "config.json" || name == "projects.json")
	return isConfig || name == ".DS_Store" || strings.HasPrefix(name, ".skilllab-tmp-")
}

func (p *uninstallPlan) changes() []fileChange {
	changes := describeEdits(p.edits)
	for _, path := range p.emptiedFiles {
		changes = append(changes, fileChange{Action: actionRemoved, Path: path})
	}
	for _, installed := range p.installedSkills {
		changes = append(changes, fileChange{Action: actionRemoved, Path: installed.Path})
	}
	for _, path := range p.backups {
		changes = append(changes, fileChange{Action: actionRemoved, Path: path})
	}
	if p.dataFolder != "" {
		changes = append(changes, fileChange{Action: actionRemoved, Path: p.dataFolder})
	}
	return changes
}

func (p *uninstallPlan) apply() error {
	if _, err := writeEdits(p.edits); err != nil {
		return err
	}
	usedFolders := p.usedSkillsFolders()
	if err := target.Apply(p.installedSkills); err != nil {
		return err
	}
	for _, folder := range usedFolders {
		p.removeEmptyFolders(folder)
	}
	for _, path := range slices.Concat(p.emptiedFiles, p.backups) {
		if err := os.Remove(path); err != nil {
			return err
		}
		p.removeEmptyFolders(filepath.Dir(path))
	}
	if p.dataFolder == "" {
		return nil
	}
	if err := os.RemoveAll(p.dataFolder); err != nil {
		return fmt.Errorf("%w (only this folder is left and skl already checked it, so add --force to finish)", err)
	}
	return nil
}

func (p *uninstallPlan) usedSkillsFolders() []string {
	return slices.DeleteFunc(slices.Clone(p.skillsFolders), func(folder string) bool {
		resolved, err := filepath.EvalSymlinks(folder)
		return err != nil || !slices.ContainsFunc(p.installedSkills, func(installed target.Action) bool {
			return filepath.Dir(installed.Path) == resolved
		})
	})
}

// removeEmptyFolders removes folder and up to two parents that are left
// empty, such as ~/.gemini/config/skills, ~/.gemini/config and ~/.gemini. It
// stops at the first folder that still holds something, and never removes home.
func (p *uninstallPlan) removeEmptyFolders(folder string) {
	for range 3 {
		if p.home == "" || folder == p.home || !strings.HasPrefix(folder, p.home+string(filepath.Separator)) {
			return
		}
		removeIfEmpty(folder)
		if isFolderNotLink(folder) {
			return
		}
		folder = filepath.Dir(folder)
	}
}

func removeIfEmpty(folder string) {
	if isFolderNotLink(folder) {
		_ = os.Remove(folder)
	}
}

func isFolderNotLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func (a *app) reportUninstall(plan *uninstallPlan, changes []fileChange, dryRun bool) {
	output := map[string]any{
		"ok":               true,
		"dry_run":          dryRun,
		"files":            append([]fileChange{}, changes...),
		"kept":             append([]string{}, plan.keptProjects...),
		"missing_projects": append([]string{}, plan.missingProjects...),
		"unpublished":      append([]string{}, plan.unpublished...),
		"next_step":        removeProgramHint(),
	}
	a.print(output, func() {
		if len(changes) == 0 {
			a.printf("Found nothing to remove.\n")
		}
		for _, change := range changes {
			a.printf("%s  %s\n%s", change.Action, a.shortPath(change.Path), change.Diff)
		}
		for _, path := range plan.keptProjects {
			a.printf("kept  %s (this is your project's own list of skills, and your team may share it)\n", a.shortPath(path))
		}
		for _, root := range plan.missingProjects {
			a.printf("not found  %s (if you moved this project, run skl uninstall inside it)\n", a.shortPath(root))
		}
		a.printf("\nTo remove the program itself, %s\n", removeProgramHint())
	})
}

func removeProgramHint() string {
	path, err := os.Executable()
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil || strings.Contains(path, "/Cellar/") {
		return "run: brew uninstall skl"
	}
	return "delete " + path
}

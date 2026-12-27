package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// Skill menus put every library skill in the agents' / and $ menus with one
// symlink per skill, pointing at the library clone. In Claude Code a
// skillOverrides entry keeps each one out of Claude's context until it is
// called. skl setup turns menus on; this file keeps them current.

// menusFile records that menus are on and which skillOverrides entries skl
// wrote. It sits beside config.json, not in it, so an older skl can still read
// config.json.
const menusFile = "menus.json"

type menuState struct {
	// ClaudeOverrides maps a Claude Code settings.json to the names skl set there.
	ClaudeOverrides map[string][]string `json:"claude_overrides"`
}

func (a *app) menusPath() string { return filepath.Join(a.home, ".skilllab", menusFile) }

func (a *app) menusOn() bool { return fileio.Exists(a.menusPath()) }

func (a *app) loadMenuState() menuState {
	state := menuState{}
	_ = fileio.ReadJSON(a.menusPath(), &state)
	if state.ClaudeOverrides == nil {
		state.ClaudeOverrides = map[string][]string{}
	}
	return state
}

func (a *app) saveMenuState(state menuState) error {
	return fileio.WriteJSON(a.menusPath(), state)
}

// wantedMenuSkills covers every library skill except the global ones, which
// are installed as real copies. Broken skills are left out and reported.
func (a *app) wantedMenuSkills() (map[string]target.WantedSkill, []string, error) {
	wanted := map[string]target.WantedSkill{}
	var skipped []string
	for _, src := range a.machine.Sources {
		repo := a.sourceDir(src)
		entries, err := os.ReadDir(filepath.Join(repo, "skills"))
		if errors.Is(err, os.ErrNotExist) && isFolder(repo) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", src.ID, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			dir, exists := source.SkillDir(repo, name)
			if !exists || name == librarySkill || slices.Contains(a.machine.Skills, name) {
				continue
			}
			loaded, err := skill.Load(dir)
			if err != nil {
				skipped = append(skipped, err.Error())
				continue
			}
			if first, taken := wanted[name]; taken {
				skipped = append(skipped, fmt.Sprintf("%s in %s: %s has a skill with the same name", name, src.ID, first.Source))
				continue
			}
			wanted[name] = target.WantedSkill{Dir: dir, Source: src.ID, Agents: loaded.Agents}
		}
	}
	return wanted, skipped, nil
}

func (a *app) claudeSettingsPath() string {
	settings, _ := claudeFilePaths(target.ClaudeDir(a.home))
	return settings
}

// planMenuLinks works out, without changing anything, which symlinks each
// agent folder would get and which names Claude Code would see as links.
func (a *app) planMenuLinks() (links map[string]map[string]string, claudeNames, skipped []string, err error) {
	wanted, skipped, err := a.wantedMenuSkills()
	if err != nil {
		return nil, nil, nil, err
	}
	folders, err := target.Folders(a.home, true, a.machine.Agents, wanted)
	if err != nil {
		return nil, nil, nil, err
	}
	claudeFolder := target.SkillsPath(a.home, true, target.ClaudeCode)
	links = map[string]map[string]string{}
	for _, folder := range folders {
		inFolder := map[string]string{}
		for name, skill := range folder.Wanted {
			path := filepath.Join(folder.Path, name)
			if _, err := os.Lstat(path); err == nil && !target.IsMenuLink(path) {
				continue
			}
			inFolder[name] = skill.Dir
		}
		links[folder.Path] = inFolder
		if slices.Contains(folder.Agents, target.ClaudeCode) && slices.Contains(a.machine.Agents, target.ClaudeCode) && sameFolder(folder.Path, claudeFolder) {
			for name := range inFolder {
				claudeNames = append(claudeNames, name)
			}
		}
	}
	slices.Sort(claudeNames)
	return links, claudeNames, skipped, nil
}

func sameFolder(first, second string) bool {
	resolve := func(path string) string {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return filepath.Clean(path)
	}
	return resolve(first) == resolve(second)
}

// syncMenus makes the symlinks and the skillOverrides entries match the
// library. It does nothing when menus are off.
func (a *app) syncMenus() ([]target.Action, []string, error) {
	if !a.menusOn() {
		return nil, nil, nil
	}
	links, claudeNames, skipped, err := a.planMenuLinks()
	if err != nil {
		return nil, skipped, err
	}
	var actions []target.Action
	for folder, wanted := range links {
		folderActions, err := target.SyncMenuLinks(folder, wanted)
		actions = append(actions, folderActions...)
		if err != nil {
			return actions, skipped, err
		}
	}
	return actions, skipped, a.syncClaudeOverrides(claudeNames)
}

// syncClaudeOverrides writes settings.json only when the names change, and
// keeps a backup of the first version it changes.
func (a *app) syncClaudeOverrides(names []string) error {
	state := a.loadMenuState()
	path := a.claudeSettingsPath()
	recorded := state.ClaudeOverrides[path]
	if slices.Equal(recorded, names) {
		return nil
	}
	edit, owned, err := planOverridesEdit(path, names, recorded)
	if err != nil {
		return err
	}
	// No backup here: setup kept one of the user's own file when it first
	// changed it, and this file now holds skl's entries too.
	if _, err := writeEdits([]fileEdit{edit}); err != nil {
		return err
	}
	state.ClaudeOverrides[path] = owned
	if len(owned) == 0 {
		delete(state.ClaudeOverrides, path)
	}
	return a.saveMenuState(state)
}

func planOverridesEdit(path string, add, remove []string) (fileEdit, []string, error) {
	var owned []string
	edit, err := planEdit(path, func(content []byte) ([]byte, error) {
		updated, names, err := agentcfg.SetSkillOverrides(content, add, remove)
		owned = names
		if err == nil && updated == nil {
			updated = content
		}
		return updated, err
	})
	return edit, owned, err
}

// planMenus adds to setup's edits what turning menus on changes: the
// skillOverrides entries in Claude Code's settings.json, merged into a hook
// edit of the same file, and a line per agent folder for the links.
func (a *app) planMenus(edits []fileEdit) ([]fileEdit, []fileChange, []string, error) {
	links, claudeNames, _, err := a.planMenuLinks()
	if err != nil {
		return nil, nil, nil, err
	}
	var changes []fileChange
	folders := make([]string, 0, len(links))
	for folder := range links {
		folders = append(folders, folder)
	}
	slices.Sort(folders)
	for _, folder := range folders {
		var lines []string
		for name := range links[folder] {
			if !target.IsMenuLink(filepath.Join(folder, name)) {
				lines = append(lines, "+ "+name+"  (link to your library)\n")
			}
		}
		if len(lines) > 0 {
			slices.Sort(lines)
			changes = append(changes, fileChange{Action: actionUpdated, Path: folder, Diff: strings.Join(lines, "")})
		}
	}
	if !slices.Contains(a.machine.Agents, target.ClaudeCode) {
		return edits, changes, nil, nil
	}
	path := a.claudeSettingsPath()
	recorded := a.loadMenuState().ClaudeOverrides[path]
	var owned []string
	for i := range edits {
		if edits[i].path == path {
			updated, names, err := agentcfg.SetSkillOverrides(edits[i].newContent, claudeNames, recorded)
			if err != nil {
				return nil, nil, nil, err
			}
			edits[i].newContent = updated
			return edits, changes, names, nil
		}
	}
	edit, owned, err := planOverridesEdit(path, claudeNames, recorded)
	if err != nil {
		return nil, nil, nil, err
	}
	edit.keepBackup = edit.oldContent != nil
	return append(edits, edit), changes, owned, nil
}

// turnOnMenus records the names setup wrote, then adds the links.
func (a *app) turnOnMenus(owned []string) error {
	state := a.loadMenuState()
	if len(owned) > 0 {
		state.ClaudeOverrides[a.claudeSettingsPath()] = owned
	}
	if err := a.saveMenuState(state); err != nil {
		return err
	}
	_, _, err := a.syncMenus()
	return err
}

// planMenuRemoval adds to setup's edits what turning menus off changes.
func (a *app) planMenuRemoval(edits []fileEdit) ([]fileEdit, []fileChange, error) {
	var changes []fileChange
	folders, err := target.Folders(a.home, true, a.machine.Agents, nil)
	if err != nil {
		return nil, nil, err
	}
	for _, folder := range folders {
		names, err := target.MenuLinkNames(folder.Path)
		if err != nil {
			return nil, nil, err
		}
		if len(names) > 0 {
			var lines []string
			for _, name := range names {
				lines = append(lines, "- "+name+"  (link to your library)\n")
			}
			changes = append(changes, fileChange{Action: actionUpdated, Path: folder.Path, Diff: strings.Join(lines, "")})
		}
	}
	for path, names := range a.loadMenuState().ClaudeOverrides {
		merged := false
		for i := range edits {
			if edits[i].path == path {
				updated, _, err := agentcfg.SetSkillOverrides(edits[i].newContent, nil, names)
				if err != nil {
					return nil, nil, err
				}
				if updated != nil {
					edits[i].newContent = updated
				}
				merged = true
			}
		}
		if !merged {
			edit, _, err := planOverridesEdit(path, nil, names)
			if err != nil {
				return nil, nil, err
			}
			edits = append(edits, edit)
		}
	}
	return edits, changes, nil
}

// turnOffMenus removes the links and the record. Call it after the settings
// edits from planMenuRemoval are written.
func (a *app) turnOffMenus() error {
	folders, err := target.Folders(a.home, true, a.machine.Agents, nil)
	if err != nil {
		return err
	}
	removals, err := target.PlanMenuLinkRemovals(folders)
	if err != nil {
		return err
	}
	if err := target.Apply(removals); err != nil {
		return err
	}
	if err := os.Remove(a.menusPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// refreshMenus keeps the menus current after a command that changed the
// library or the global skills. A problem here never fails that command.
func (a *app) refreshMenus() {
	if _, _, err := a.syncMenus(); err != nil && !a.json {
		a.printf("Warning: couldn't refresh the skill menus: %s\n", withoutControlCharacters(err.Error()))
	}
}

// startBackgroundRefresh is a variable so that tests don't start processes.
var startBackgroundRefresh = func() error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	command := exec.Command(program, "hook", "refresh", "--json")
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

// refreshInBackground lets a session start at once. New skills show up in the next one.
func (a *app) refreshInBackground() {
	if a.menusOn() {
		_ = startBackgroundRefresh()
	}
}

func (a *app) hookRefreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "refresh",
		Short:             "Pull the library and refresh the skill menus, in the background",
		Hidden:            true,
		Args:              cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error { return a.loadEnvironment() },
		RunE: func(*cobra.Command, []string) error {
			if !a.menusOn() {
				return nil
			}
			var pullErr error
			if a.claimPull(time.Now()) {
				// The same pull as skl update, so a rebuilt index.json and local
				// edits are kept.
				pullErr = a.pullSources()
				a.recordPull(time.Now(), pullErr)
			}
			_, _, err := a.syncMenus()
			return errors.Join(pullErr, err)
		},
	}
}

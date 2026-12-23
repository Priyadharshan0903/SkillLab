package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	checkOK       = "ok"
	checkProblem  = "problem"
	checkOptional = "optional"

	networkTimeout = 10 * time.Second
)

// releasesRepo is where skl doctor looks for a newer version. Tests point it
// at a local repo.
var releasesRepo = "https://github.com/Priyadharshan0903/SkillLab"

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Fix    string `json:"fix,omitempty"`
}

type doctor struct {
	*app
	offline bool
	checks  []doctorCheck
}

func (a *app) doctorCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Find setup problems and say how to fix each one, without changing anything",
		Long: "Checks git, your library, your config files, the installed skills, and what skl setup\n" +
			"added for each agent that is turned on, then says how to fix each problem.\n" +
			"It only reads, and keeps going after a failed check. [!!] is a problem, [--] an optional\n" +
			"extra. It exits with 1 only when there is a problem.\n\n" +
			"Without --offline it also asks your skills repos and SkillLab's own repo for news,\n" +
			"and skips those checks quietly if the network isn't there.",
		Args: cobra.NoArgs,
		// doctor must run when the config is broken, so it loads the
		// environment itself and reports what failed.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(*cobra.Command, []string) error {
			d := &doctor{app: a, offline: offline}
			d.run()
			problems := slices.ContainsFunc(d.checks, func(c doctorCheck) bool { return c.Status == checkProblem })
			a.print(map[string]any{"ok": !problems, "checks": d.checks}, d.printChecks)
			if problems {
				return errAlreadyReported
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "skip the checks that need the network")
	return cmd
}

func (d *doctor) ok(format string, args ...any) {
	d.checks = append(d.checks, doctorCheck{Name: fmt.Sprintf(format, args...), Status: checkOK})
}

func (d *doctor) problem(fix, format string, args ...any) {
	d.checks = append(d.checks, doctorCheck{Name: fmt.Sprintf(format, args...), Status: checkProblem, Fix: fix})
}

func (d *doctor) optional(fix, format string, args ...any) {
	d.checks = append(d.checks, doctorCheck{Name: fmt.Sprintf(format, args...), Status: checkOptional, Fix: fix})
}

func (d *doctor) printChecks() {
	for _, c := range d.checks {
		mark := map[string]string{checkOK: "[ok]", checkProblem: "[!!]", checkOptional: "[--]"}[c.Status]
		d.printf("%s %s\n", mark, withoutControlCharacters(c.Name))
		if c.Fix != "" {
			label := "fix"
			if c.Status == checkOptional {
				label = "add it"
			}
			d.printf("     %s: %s\n", label, withoutControlCharacters(c.Fix))
		}
	}
}

func (d *doctor) run() {
	gitOK := d.checkGit()
	d.checkSklOnPath()
	if !d.loadEnvironment() {
		return
	}
	if gitOK {
		d.checkLibraries()
	}
	d.checkBackgroundPull()
	scopes := d.checkProject()
	if gitOK && len(d.machine.Sources) > 0 {
		d.checkInstalledSkills(scopes)
	}
	d.checkAgents()
	if gitOK && !d.offline {
		d.checkVersion()
	}
}

func (d *doctor) checkGit() bool {
	path, err := exec.LookPath("git")
	if err != nil {
		d.problem("install git, which skl uses for your library", "git is not installed")
		return false
	}
	d.ok("git is installed (%s)", d.shortPath(path))
	return true
}

func (d *doctor) checkSklOnPath() {
	var found []string
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, "skl")
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if !seen[real] {
			seen[real] = true
			found = append(found, path)
		}
	}
	switch len(found) {
	case 0:
		d.problem("put the folder that holds skl on your PATH, because the session hooks run skl by name", "skl is not on your PATH")
	case 1:
		d.ok("one skl on your PATH (%s)", found[0])
	default:
		d.problem(fmt.Sprintf("remove the copies you don't use; %s runs, because it comes first", found[0]),
			"%d different skl programs are on your PATH: %s", len(found), strings.Join(found, ", "))
	}
}

// loadEnvironment is the root command's setup, but a broken config becomes a
// problem to report instead of an error.
func (d *doctor) loadEnvironment() bool {
	var err error
	if d.home, err = os.UserHomeDir(); err != nil {
		d.problem("set HOME", "can't find your home folder: %v", err)
		return false
	}
	cwd, err := os.Getwd()
	if err == nil {
		d.cwd, err = filepath.EvalSymlinks(cwd)
	}
	if err != nil {
		d.problem("run skl from a folder that exists", "can't read the current folder: %v", err)
		return false
	}
	configPath := filepath.Join(d.home, ".skilllab", "config.json")
	d.machine, err = config.LoadMachine(d.home, target.Agents())
	if err != nil {
		d.problem(fmt.Sprintf("fix %s by hand, or move it aside and run skl init --repo <url> again", d.shortPath(configPath)),
			"%s can't be read: %v", d.shortPath(configPath), err)
		// Keep checking the agents as if none had been chosen yet.
		d.machine = &config.Machine{Agents: target.Agents()}
		return true
	}
	d.ok("%s can be read", d.shortPath(configPath))
	return true
}

// checkBackgroundPull reports what the session hook's last background pull
// did, as recorded in ~/.skilllab/last-pull. It reads only that file, so it
// works offline too. The pull runs only while the skill menus are on.
func (d *doctor) checkBackgroundPull() {
	if !d.menusOn() {
		return
	}
	state := d.loadPullState()
	when := func(t time.Time) string { return t.Local().Format("2 Jan 2006 15:04") }
	switch {
	case state.Tried.IsZero():
		d.ok("the background pull hasn't run yet; the session hook starts it")
	case state.Error == "":
		d.ok("the background pull works: your library last synced %s", when(state.Synced))
	default:
		synced := "it has never synced"
		if !state.Synced.IsZero() {
			synced = "it last synced " + when(state.Synced)
		}
		d.problem("skl update, which pulls in the foreground and shows the whole error",
			"the background pull failed at %s, so your library isn't current (%s): %s", when(state.Tried), synced, state.Error)
	}
}

func (d *doctor) checkLibraries() {
	if len(d.machine.Sources) == 0 {
		d.problem("skl init --repo <url>", "no library is set up")
		return
	}
	for _, src := range d.machine.Sources {
		d.checkLibrary(src)
	}
}

func (d *doctor) checkLibrary(src config.Source) {
	dir := d.sourceDir(src)
	name := "library " + src.ID
	if !fileio.Exists(filepath.Join(dir, ".git")) {
		d.problem("skl init --repo "+src.ID, "%s: its clone at %s is missing", name, d.shortPath(dir))
		return
	}
	git := source.Git{NoPrompt: true}
	if what, err := git.UnfinishedMerge(dir); err != nil {
		d.problem("check the repo with git status in "+d.shortPath(dir), "%s: git can't read it: %v", name, err)
		return
	} else if what != "" {
		d.problem(fmt.Sprintf("finish or undo the %s with git status in %s (git merge --abort or git rebase --abort undoes it)", what, d.shortPath(dir)),
			"%s: an unfinished %s is in the way", name, what)
	}
	built, err := index.Build(dir, target.Agents())
	count := 0
	if built != nil {
		count = len(built.Skills)
	}
	if err != nil && !strings.Contains(err.Error(), "has no skills/ folder") {
		d.problem("fix the files named, then run skl index", "%s: some skills can't be used: %v", name, err)
	}
	unpublished, err := git.UnpublishedSkills(dir)
	if err != nil {
		d.problem("check the repo with git status in "+d.shortPath(dir), "%s: git can't read it: %v", name, err)
		return
	}
	if len(unpublished) > 0 {
		d.problem("skl push", "%s: %s changed here but not published: %s", name, plural(len(unpublished), "skill"), strings.Join(unpublished, ", "))
	}
	if ahead, err := git.CommitsAhead(dir); err == nil && ahead > 0 {
		d.problem("skl push", "%s: %s here not pushed yet", name, plural(ahead, "commit"))
	}
	state := ""
	if !d.offline {
		behind, err := git.RemoteHasNewCommits(dir, networkTimeout)
		switch {
		case err != nil && strings.Contains(err.Error(), "upstream"):
		case err != nil:
			d.problem("check your network and your access to the repo", "%s: can't reach it: %v", name, err)
			return
		case behind:
			d.problem("skl update", "%s: the remote has changes this machine doesn't have", name)
			return
		default:
			state = ", up to date"
		}
	}
	d.ok("%s: %s%s", name, plural(count, "skill"), state)
}

func (d *doctor) checkProject() []*scope {
	root, err := config.FindProject(d.cwd, d.home)
	if err != nil || !fileio.Exists(filepath.Join(root, config.ProjectFile)) {
		return []*scope{d.globalScope()}
	}
	path := filepath.Join(root, config.ProjectFile)
	project, _, err := config.LoadProject(root, d.machine.Agents)
	if err != nil {
		d.problem("fix "+d.shortPath(path)+" by hand so it holds one JSON object", "%s can't be read: %v", d.shortPath(path), err)
		return []*scope{d.globalScope()}
	}
	d.ok("%s can be read (%s)", d.shortPath(path), plural(len(project.Skills), "skill"))
	scopes, err := d.scopesInUse(false, false)
	if err != nil {
		d.problem("check the project with skl status", "can't plan this project's skills: %v", err)
		return []*scope{d.globalScope()}
	}
	return scopes
}

// checkInstalledSkills compares each installed copy with the library on this
// machine, so it needs no network.
func (d *doctor) checkInstalledSkills(scopes []*scope) {
	total, fine := 0, 0
	for _, s := range scopes {
		statuses, err := d.scopeStatuses(s, d.home)
		if err != nil {
			d.problem("check with skl status", "%s skills can't be compared with your library: %v", s.kind(), err)
			continue
		}
		for _, status := range statuses {
			total++
			where := d.shortPath(status.Path)
			switch status.Status {
			case target.UpToDate, target.Unpublished:
				fine++
			case target.OutOfDate, target.Missing, target.PendingRemoval:
				d.problem(syncCommand(s), "%s: %s", where, strings.ReplaceAll(string(status.Status), "_", " "))
			case target.Edited:
				d.problem(fmt.Sprintf("keep your edit with skl import %s and skl push, or replace it with %s --force", where, syncCommand(s)),
					"%s was edited, so skl leaves it alone", where)
			case target.MissingRemote:
				d.problem(fmt.Sprintf("skl update, or skl remove %s if you don't need it", status.Skill),
					"%s: %s isn't in your library", where, status.Skill)
			case target.Unmanaged:
				d.problem("rename or remove the folder; skl never touches folders it didn't install",
					"%s is in the way: skl didn't install it", where)
			}
		}
	}
	if total > 0 && fine == total {
		d.ok("installed skills: %s match your library", plural(total, "copy"))
	}
}

func syncCommand(s *scope) string {
	if s.global {
		return "skl sync --global"
	}
	return "skl sync"
}

func (d *doctor) checkAgents() {
	settingsPath, notePath := claudeFilePaths(target.ClaudeDir(d.home))
	settings, settingsErr := readFileIfExists(settingsPath)
	note, noteErr := readFileIfExists(notePath)
	for _, agent := range d.machine.Agents {
		path := filepath.Join(target.SkillsPath(d.home, true, agent), librarySkill, skill.FileName)
		if fileio.Exists(path) {
			d.ok("%s has the skilllab skill", agent)
		} else {
			d.problem("skl setup", "%s doesn't have the skilllab skill, so it won't look for skills", agent)
		}
	}
	if slices.Contains(d.machine.Agents, target.ClaudeCode) {
		d.agentFile("Claude Code session hook", "skl setup --hook", settingsPath, settingsErr, agentcfg.ClaudeSettings.HasSessionHook(settings))
		d.agentFile("CLAUDE.md note", "skl setup --claude-md", notePath, noteErr, agentcfg.HasNote(string(note)))
	}
	for _, hook := range d.separateHooks(&setupOptions{}) {
		if !slices.Contains(d.machine.Agents, hook.agent) {
			continue
		}
		content, err := readFileIfExists(hook.path)
		d.agentFile(hook.agentName+" session hook", "skl setup "+hook.flag, hook.path, err, hook.file.HasSessionHook(content))
	}
}

func (d *doctor) agentFile(name, fix, path string, readErr error, installed bool) {
	switch {
	case readErr != nil:
		d.problem("check that you can read "+d.shortPath(path), "%s: %v", name, readErr)
	case installed:
		d.ok("%s is installed", name)
	default:
		d.optional(fix, "%s is not installed (optional)", name)
	}
}

func (d *doctor) checkVersion() {
	current := version()
	if !strings.HasPrefix(current, "v") {
		return
	}
	latest, err := (source.Git{NoPrompt: true}).LatestTag(releasesRepo, networkTimeout)
	if err != nil {
		return // offline or unreachable: skip quietly
	}
	if source.CompareVersions(latest, current) > 0 {
		d.optional("brew upgrade skl", "skl %s is available; you have %s", latest, current)
		return
	}
	d.ok("skl %s is the newest version", current)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if strings.HasSuffix(word, "y") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(word, "y"))
	}
	return fmt.Sprintf("%d %ss", n, word)
}

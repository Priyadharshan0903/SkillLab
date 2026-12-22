package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	pullStampFile    = "last-pull"
	timeBetweenPulls = 10 * time.Minute
)

func (a *app) linkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "link",
		Short: "Suggest every library skill by name in your agents' menus",
		Long: "Adds a small launcher for each library skill, so your agents suggest it when you type its name:\n" +
			"/name in Claude Code and Cursor, $name in Codex. A launcher holds no instructions. It points the\n" +
			"agent to the skill in your library, and stays out of the agent's context until you use it.\n\n" +
			"skl update keeps the launchers matched to your library, and so does the session hook.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.requireSources(); err != nil {
				return err
			}
			a.machine.Launchers = true
			if err := a.machine.Save(a.home); err != nil {
				return err
			}
			return a.syncAndReportLaunchers()
		},
	}
}

func (a *app) unlinkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unlink",
		Short: "Remove the launchers that skl link added",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			a.machine.Launchers = false
			if err := a.machine.Save(a.home); err != nil {
				return err
			}
			return a.syncAndReportLaunchers()
		},
	}
}

func (a *app) syncAndReportLaunchers() error {
	actions, skipped, err := a.syncLaunchers()
	if err != nil {
		return err
	}
	suggested := []string{}
	for _, action := range actions {
		if action.Kind != target.Removed && !slices.Contains(suggested, action.Skill) {
			suggested = append(suggested, action.Skill)
		}
	}
	slices.Sort(suggested)
	a.print(map[string]any{"linked": a.machine.Launchers, "suggested": suggested, "skipped": append([]string{}, skipped...), "actions": append([]target.Action{}, actions...)}, func() {
		for _, action := range actions {
			if action.Kind != target.Unchanged {
				a.printf("%-9s  %s\n", action.Kind, a.shortPath(action.Path))
			}
		}
		for _, reason := range skipped {
			a.printf("skipped    %s\n", withoutControlCharacters(reason))
		}
		if a.machine.Launchers {
			a.printf("Skills suggested by name: %d. Start a new agent session to see them.\n", len(suggested))
		} else {
			a.printf("Your agents no longer suggest library skills by name.\n")
		}
	})
	return nil
}

// refreshLaunchers keeps the launchers current after a command that changed the
// library or the global skills. A problem here never fails that command.
func (a *app) refreshLaunchers() {
	if !a.machine.Launchers {
		return
	}
	if _, _, err := a.syncLaunchers(); err != nil && !a.json {
		a.printf("Warning: couldn't refresh the launchers: %s\n", withoutControlCharacters(err.Error()))
	}
}

func (a *app) syncLaunchers() (actions []target.Action, skipped []string, err error) {
	wanted := map[string]target.WantedSkill{}
	launchers := map[string]target.Launcher{}
	if a.machine.Launchers {
		if wanted, launchers, skipped, err = a.wantedLaunchers(); err != nil {
			return nil, nil, err
		}
	}
	folders, err := target.Folders(a.home, true, a.machine.Agents, wanted)
	if err != nil {
		return nil, nil, err
	}
	for _, folder := range folders {
		inFolder := map[string]target.Launcher{}
		for name := range folder.Wanted {
			inFolder[name] = launchers[name]
		}
		folderActions, err := target.SyncLaunchers(folder, inFolder)
		actions = append(actions, folderActions...)
		if err != nil {
			return actions, skipped, err
		}
	}
	return actions, skipped, nil
}

// wantedLaunchers covers every library skill except the global ones, which the
// agents already suggest themselves.
func (a *app) wantedLaunchers() (map[string]target.WantedSkill, map[string]target.Launcher, []string, error) {
	wanted, launchers := map[string]target.WantedSkill{}, map[string]target.Launcher{}
	var skipped []string
	for _, src := range a.machine.Sources {
		repo := a.sourceDir(src)
		entries, err := os.ReadDir(filepath.Join(repo, "skills"))
		if errors.Is(err, os.ErrNotExist) && isFolder(repo) {
			continue
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", src.ID, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			dir, exists := source.SkillDir(repo, name)
			if !exists || slices.Contains(a.machine.Skills, name) {
				continue
			}
			loaded, err := skill.Load(dir)
			if err != nil {
				skipped = append(skipped, err.Error())
				continue
			}
			if first, taken := launchers[name]; taken {
				skipped = append(skipped, fmt.Sprintf("%s in %s: %s has a skill with the same name", name, src.ID, first.Source))
				continue
			}
			wanted[name] = target.WantedSkill{Dir: dir, Source: src.ID, Agents: loaded.Agents}
			launchers[name] = target.Launcher{Name: name, Description: withoutControlCharacters(loaded.Description), Source: src.ID, Dir: a.pathFromHome(dir)}
		}
	}
	return wanted, launchers, skipped, nil
}

func (a *app) pathFromHome(path string) string {
	if relative, err := filepath.Rel(a.home, path); err == nil && filepath.IsLocal(relative) {
		return "~/" + filepath.ToSlash(relative)
	}
	return path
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
	machine, err := config.LoadMachine(a.home, target.Agents())
	if err == nil && machine.Launchers {
		_ = startBackgroundRefresh()
	}
}

func (a *app) hookRefreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "refresh",
		Short:             "Pull the library and refresh the launchers, in the background",
		Hidden:            true,
		Args:              cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error { return a.loadEnvironment() },
		RunE: func(*cobra.Command, []string) error {
			if !a.machine.Launchers {
				return nil
			}
			var pullErr error
			if a.claimPull() {
				pullErr = a.pullSources()
			}
			_, _, err := a.syncLaunchers()
			return errors.Join(pullErr, err)
		},
	}
}

// claimPull keeps sessions that start close together from all contacting the remote.
func (a *app) claimPull() bool {
	stamp := filepath.Join(a.home, ".skilllab", pullStampFile)
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < timeBetweenPulls {
		return false
	}
	return os.WriteFile(stamp, nil, 0o644) == nil
}

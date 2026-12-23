package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/examples"
	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const librarySkill = "skilllab"

type setupOptions struct {
	hooks         []string
	hook          bool
	claudeNote    bool
	codexHook     bool
	cursorHook    bool
	force         bool
	dryRun        bool
	yes           bool
	sourceAddress string
	// codexPrompt adds the opt-in prompt hook, which isn't a session hook.
	codexPrompt bool
	// menus puts every library skill in the agents' / and $ menus.
	menus bool
}

type setupCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Path string `json:"path"`

	expected bool
}

func (a *app) setupCmd() *cobra.Command {
	var options setupOptions
	var show, uninstall bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Teach your agents to find skills in your library",
		Long: "Installs the skilllab skill for every project on this machine. It tells your agents\n" +
			"to search your library with skl when they need a skill they don't have.\n" +
			"If your library doesn't have the skill yet, setup adds it there first.\n\n" +
			"--hooks all adds a session hook that tells each agent that is turned on about skl at the\n" +
			"start of every session. --hooks codex,cursor picks the agents instead. Codex runs its hook\n" +
			"once you trust it with /hooks. --claude-md also adds a short note to Claude Code's CLAUDE.md.\n" +
			"--hook, --codex-hook and --cursor-hook add one agent's hook, as before.\n\n" +
			"--menus puts every library skill in your agents' menus: /name in Claude Code and Cursor,\n" +
			"$name in Codex. It adds a link to the skill in your library for each one, and in Claude Code\n" +
			"keeps each out of the agent's context until you call it. skl update keeps them current.\n" +
			"Setup shows every change and asks once before writing. Run it again to refresh what it installed.",
		Example: "  skl setup\n  skl setup --hooks all\n  skl setup --hooks codex,cursor\n  skl setup --hooks all --claude-md --dry-run\n  skl setup --show\n  skl setup --uninstall --hooks all\n  skl setup --uninstall",
		Args:    cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.chooseHooks(&options, uninstall); err != nil {
				return err
			}
			switch {
			case show:
				return a.showSetup()
			case uninstall:
				return a.uninstallSetup(options)
			}
			return a.installSetup(options)
		},
	}
	cmd.Flags().BoolVar(&options.force, "force", false, "replace an installed copy even if it was edited")
	cmd.Flags().StringSliceVar(&options.hooks, "hooks", nil, "add session hooks that tell agents about skl: all for every agent that is turned on, or names such as codex,cursor")
	cmd.Flags().BoolVar(&options.hook, "hook", false, "also add a Claude Code session hook that tells agents about skl")
	cmd.Flags().BoolVar(&options.claudeNote, "claude-md", false, "also add a short note about skl to Claude Code's CLAUDE.md")
	cmd.Flags().BoolVar(&options.codexHook, "codex-hook", false, "also add a Codex session hook that tells agents about skl")
	cmd.Flags().BoolVar(&options.cursorHook, "cursor-hook", false, "also add a Cursor session hook that tells agents about skl")
	cmd.Flags().BoolVar(&options.menus, "menus", false, "also put every library skill in the agents' / and $ menus, without loading it into context")
	cmd.Flags().BoolVar(&options.codexPrompt, "codex-prompt-hook", false, "also add a Codex prompt hook that points the agent at a skill when the whole prompt is one of its triggers")
	cmd.Flags().BoolVar(&options.dryRun, "dry-run", false, "show what the hook, --claude-md and --uninstall options would change, and change nothing")
	cmd.Flags().BoolVar(&show, "show", false, "show what setup has installed, and change nothing")
	cmd.Flags().BoolVar(&uninstall, "uninstall", false, "take away what setup added; alone, it removes the skill, the hooks and the note")
	cmd.Flags().BoolVarP(&options.yes, "yes", "y", false, "make the changes without asking")
	cmd.Flags().StringVar(&options.sourceAddress, "source", "", "skills repo to use, if you have several")
	for _, other := range []string{"dry-run", "uninstall", "hooks", "hook", "claude-md", "codex-hook", "cursor-hook", "yes", "force"} {
		cmd.MarkFlagsMutuallyExclusive("show", other)
	}

	cmd.MarkFlagsMutuallyExclusive("show", "codex-prompt-hook")
	cmd.MarkFlagsMutuallyExclusive("show", "menus")
	return cmd
}

// hooksForAll is the value of --hooks that means every agent.
const hooksForAll = "all"

// chooseHooks turns --hooks into the per-agent options. all means every agent
// that is turned on, or for --uninstall, every agent that has the hook.
func (a *app) chooseHooks(options *setupOptions, uninstall bool) error {
	if len(options.hooks) == 0 {
		return nil
	}
	enabled := map[string]*bool{target.ClaudeCode: &options.hook}
	for _, hook := range a.separateHooks(options) {
		enabled[hook.agent] = hook.enabled
	}
	for _, value := range options.hooks {
		value = strings.TrimSpace(strings.ToLower(value))
		switch {
		case value == hooksForAll:
			if len(options.hooks) > 1 {
				return fmt.Errorf("--hooks takes %s or agent names, not both", hooksForAll)
			}
			if uninstall {
				return a.chooseInstalledHooks(options)
			}
			for _, agent := range a.machine.Agents {
				if flag, ok := enabled[agent]; ok {
					*flag = true
				}
			}
			if len(a.machine.Agents) == 0 {
				return fmt.Errorf("no agents are turned on; choose some of %s with: skl agents --global <name>...", strings.Join(target.Agents(), ", "))
			}
		case enabled[value] != nil:
			*enabled[value] = true
		default:
			return fmt.Errorf("--hooks: unknown agent %q; use %s or some of %s", value, hooksForAll, strings.Join(target.Agents(), ", "))
		}
	}
	return nil
}

func (a *app) chooseInstalledHooks(options *setupOptions) error {
	settingsPath, _ := claudeFilePaths(target.ClaudeDir(a.home))
	settings, err := readFileIfExists(settingsPath)
	if err != nil {
		return err
	}
	options.hook = agentcfg.ClaudeSettings.HasSessionHook(settings)
	for _, hook := range a.separateHooks(options) {
		installed, err := hook.installed()
		if err != nil {
			return err
		}
		*hook.enabled = installed
	}
	if !options.hook && !options.codexHook && !options.cursorHook {
		return errors.New("no agent has a session hook from skl, so there is nothing to remove")
	}
	return nil
}

func (a *app) installSetup(options setupOptions) error {
	if err := a.requireSources(); err != nil {
		return err
	}
	s := a.globalScope()
	if err := a.checkSetupAgents(s.agents, options); err != nil {
		return err
	}
	edits, err := a.planAgentEdits(options, false)
	if err != nil {
		return err
	}
	var menuChanges []fileChange
	var ownedOverrides []string
	if options.menus {
		if edits, menuChanges, ownedOverrides, err = a.planMenus(edits); err != nil {
			return err
		}
	}
	changes := append(describeEdits(edits), menuChanges...)
	if options.dryRun {
		a.previewChanges(changes)
		return nil
	}
	confirmed, err := a.confirmChanges(changes, options.yes)
	if err != nil {
		return err
	}
	if !confirmed {
		a.printf("Left your agent's files alone.\n")
		edits = nil
	}

	addedToLibrary, err := a.ensureLibrarySkill(s, options.sourceAddress)
	if err != nil {
		return err
	}
	s.addSkill(librarySkill)
	if err := a.stopOnConflict(s, options.force); err != nil {
		return err
	}
	written, err := writeEdits(edits)
	if err != nil {
		return err
	}
	installed, err := a.installAndSave(s, []string{librarySkill}, options.force)
	if err != nil {
		return err
	}
	if confirmed && options.menus {
		if err := a.turnOnMenus(ownedOverrides); err != nil {
			return err
		}
	}
	if err := a.reportWithFiles(written, installed); err != nil || a.json {
		return err
	}
	if confirmed && options.menus {
		a.printf("Your library skills are in the / and $ menus. skl update keeps them current.\n")
	}
	if addedToLibrary {
		a.printf("Added %s to your library. To use it on your other machines, run: skl push\n", librarySkill)
	}
	if (options.codexHook || options.codexPrompt) && confirmed {
		a.printf("Codex skips a new or changed hook until you trust it. To review it, run /hooks in Codex.\n")
	}
	a.printf("Start a new agent session to use it.\n")
	return nil
}

func (a *app) checkSetupAgents(agents []string, options setupOptions) error {
	if len(agents) == 0 {
		return fmt.Errorf("no agents are turned on; choose some of %s with: skl agents --global <name>...", strings.Join(target.Agents(), ", "))
	}
	if (options.hook || options.claudeNote) && !slices.Contains(agents, target.ClaudeCode) {
		return errors.New("--hook and --claude-md are for Claude Code, which isn't turned on; run: skl agents --global claude-code " + strings.Join(agents, " "))
	}
	for _, hook := range a.separateHooks(&options) {
		if *hook.enabled && !slices.Contains(agents, hook.agent) {
			return fmt.Errorf("%s is for %s, which isn't turned on; run: skl agents --global %s %s", hook.flag, hook.agentName, hook.agent, strings.Join(agents, " "))
		}
	}
	if options.codexPrompt && !slices.Contains(agents, target.Codex) {
		return fmt.Errorf("--codex-prompt-hook is for Codex, which isn't turned on; run: skl agents --global %s %s", target.Codex, strings.Join(agents, " "))
	}
	return nil
}

func (a *app) uninstallSetup(options setupOptions) error {
	removeEverything := !options.hook && !options.claudeNote && !options.codexHook && !options.cursorHook && !options.codexPrompt && !options.menus
	if removeEverything {
		options.hook, options.claudeNote = true, true
		installed, err := a.codexPromptHookInstalled()
		if err != nil {
			return err
		}
		options.codexPrompt = installed
		for _, hook := range a.separateHooks(&options) {
			installed, err := hook.installed()
			if err != nil {
				return err
			}
			*hook.enabled = installed
		}
	}
	s := a.globalScope()
	edits, err := a.planAgentEdits(options, true)
	if err != nil {
		return err
	}
	var menuChanges []fileChange
	removeMenus := (removeEverything || options.menus) && a.menusOn()
	if removeMenus {
		if edits, menuChanges, err = a.planMenuRemoval(edits); err != nil {
			return err
		}
	}
	changes := append(describeEdits(edits), menuChanges...)
	if removeEverything && slices.Contains(s.skills, librarySkill) {
		changes = append(changes, a.librarySkillRemovals(s.agents)...)
	}
	if options.dryRun {
		a.previewChanges(changes)
		return nil
	}
	confirmed, err := a.confirmChanges(changes, options.yes)
	if err != nil {
		return err
	}
	if !confirmed {
		a.printf("Nothing removed.\n")
		return nil
	}

	removeSkill := removeEverything && s.removeSkill(librarySkill)
	if removeSkill {
		if err := a.stopOnConflict(s, options.force); err != nil {
			return err
		}
	}
	written, err := writeEdits(edits)
	if err != nil {
		return err
	}
	if removeMenus {
		if err := a.turnOffMenus(); err != nil {
			return err
		}
	}
	if !removeEverything {
		return a.reportWithFiles(written)
	}
	if !removeSkill {
		return a.reportWithFiles(written, newResult(s, nil))
	}
	removed, err := a.installAndSave(s, []string{librarySkill}, options.force)
	if err != nil {
		return err
	}
	return a.reportWithFiles(written, removed)
}

func (a *app) stopOnConflict(s *scope, force bool) error {
	actions, err := a.plan(s, []string{librarySkill}, force)
	if err != nil {
		return err
	}
	if conflicts := conflictsIn(actions); len(conflicts) > 0 {
		return a.report(newResult(s, conflicts))
	}
	return nil
}

func (a *app) librarySkillRemovals(agents []string) []fileChange {
	var removals []fileChange
	seen := map[string]bool{}
	for _, agent := range agents {
		path := filepath.Join(target.SkillsPath(a.home, true, agent), librarySkill)
		if !seen[path] && fileio.Exists(path) {
			seen[path] = true
			removals = append(removals, fileChange{Action: actionRemoved, Path: path})
		}
	}
	return removals
}

func (a *app) ensureLibrarySkill(s *scope, sourceAddress string) (added bool, err error) {
	_, err = a.findSkillToAdd(librarySkill, s, sourceAddress)
	if !errors.Is(err, errSkillNotFound) {
		return false, err
	}
	src, err := a.chosenOrOnlySource(sourceAddress)
	if err != nil {
		return false, err
	}
	repo := a.sourceDir(src)
	if err := a.pullLibrary(repo); err != nil {
		return false, fmt.Errorf("couldn't check whether your skills repo already has %s: %w", librarySkill, err)
	}
	if _, exists := source.SkillDir(repo, librarySkill); exists {
		return false, nil
	}
	path, err := createSkill(repo, librarySkill, examples.LibrarySkill)
	if errors.Is(err, errSkillFolderExists) {
		return false, fmt.Errorf("%s exists but has no %s; fix or delete it first", a.shortPath(filepath.Dir(path)), skill.FileName)
	}
	return err == nil, err
}

func (a *app) showSetup() error {
	claudeDir := target.ClaudeDir(a.home)
	settingsPath, notePath := claudeFilePaths(claudeDir)
	settings, err := readFileIfExists(settingsPath)
	if err != nil {
		return err
	}
	note, err := readFileIfExists(notePath)
	if err != nil {
		return err
	}
	claudeSkill := filepath.Join(target.SkillsPath(a.home, true, target.ClaudeCode), librarySkill, skill.FileName)
	sharedSkill := filepath.Join(target.SkillsPath(a.home, true, target.Codex), librarySkill, skill.FileName)
	usesClaude := a.usesAgent(target.ClaudeCode)
	checks := []setupCheck{
		{"skilllab skill for Claude Code", fileio.Exists(claudeSkill), claudeSkill, usesClaude},
		{"skilllab skill for Codex and Cursor", fileio.Exists(sharedSkill), sharedSkill, a.usesAgent(target.Codex) || a.usesAgent(target.Cursor)},
		{"session hook (--hook)", agentcfg.ClaudeSettings.HasSessionHook(settings), settingsPath, usesClaude},
		{"CLAUDE.md note (--claude-md)", agentcfg.HasNote(string(note)), notePath, usesClaude},
	}
	for _, hook := range a.separateHooks(&setupOptions{}) {
		installed, err := hook.installed()
		if err != nil {
			return err
		}
		checks = append(checks, setupCheck{hook.agentName + " session hook (" + hook.flag + ")", installed, hook.path, a.usesAgent(hook.agent)})
	}
	promptHook, err := a.codexPromptHookInstalled()
	if err != nil {
		return err
	}
	codexPath := filepath.Join(target.CodexDir(a.home), "hooks.json")
	checks = append(checks, setupCheck{"Codex prompt hook (--codex-prompt-hook)", promptHook, codexPath, false})
	checks = append(checks, setupCheck{"library skills in the / and $ menus (--menus)", a.menusOn(), a.menusPath(), false})
	checks = slices.DeleteFunc(checks, func(check setupCheck) bool { return !check.expected && !check.OK })
	allOK := !slices.ContainsFunc(checks, func(check setupCheck) bool { return !check.OK })
	a.print(map[string]any{"ok": allOK, "claude_dir": claudeDir, "checks": checks}, func() {
		a.printf("Claude Code folder: %s\n", a.shortPath(claudeDir))
		for _, check := range checks {
			mark := "[--]"
			if check.OK {
				mark = "[ok]"
			}
			a.printf("%s %s  %s\n", mark, check.Name, a.shortPath(check.Path))
		}
	})
	return nil
}

func (a *app) usesAgent(agent string) bool {
	return slices.Contains(a.machine.Agents, agent)
}

func (a *app) codexPromptHookInstalled() (bool, error) {
	content, err := readFileIfExists(filepath.Join(target.CodexDir(a.home), "hooks.json"))
	return agentcfg.CodexPromptHooks.HasSessionHook(content), err
}

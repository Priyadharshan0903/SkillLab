package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetup(t *testing.T) {
	e := newEnv(t)
	e.fails("no skills repo is set up yet", "setup")
	bare, clone := e.remote()
	globalAgents := filepath.Join(e.home, ".agents", "skills")

	if out := e.ok("setup"); !strings.Contains(out, "skl push") {
		t.Errorf("setup should say how to publish the new skill, got %q", out)
	}
	e.installed(e.globalClaude, "skilllab")
	e.installed(globalAgents, "skilllab")
	if !strings.Contains(e.read(filepath.Join(e.globalClaude, "skilllab", "SKILL.md")), "skl search") {
		t.Error("the installed skill should explain skl search")
	}
	if out := e.ok("setup"); strings.Contains(out, "skl push") {
		t.Errorf("a second setup must not add the skill again: %q", out)
	}
	e.ok("push") // the built-in skill is valid and contains no secrets
	if !strings.Contains(e.git(bare, "ls-tree", "-r", "--name-only", "HEAD"), "skills/skilllab/SKILL.md") {
		t.Error("the skill was not published")
	}

	// A customised copy in the library is kept.
	library := filepath.Join(clone, "skills", "skilllab", "SKILL.md")
	custom := strings.Replace(e.read(library), "# SkillLab", "# My SkillLab", 1)
	e.write(library, custom)
	e.ok("setup")
	if e.read(library) != custom || !strings.Contains(e.read(filepath.Join(e.globalClaude, "skilllab", "SKILL.md")), "# My SkillLab") {
		t.Error("setup should install the library's own copy and leave it alone")
	}

	// A hand-made global skill is never replaced.
	e.ok("remove", "--global", "skilllab")
	mine := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(mine, "my own")
	e.fails("skl didn't install it", "setup", "--force")
	if e.read(mine) != "my own" {
		t.Error("a hand-made skill was changed")
	}
}

// The second machine's clone is older than the skill published by the first.
func TestSetupUsesPublishedSkill(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	other := filepath.Join(e.home, "other")
	e.git(e.home, "clone", "--quiet", bare, other)
	e.skill(other, "skilllab", "Published from another machine.")
	e.commit(other)
	e.git(other, "push", "--quiet", "origin", "HEAD")

	var out struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--json")), &out); err != nil || !out.OK {
		t.Errorf("setup --json: ok %v, %v", out.OK, err)
	}
	if got := e.read(filepath.Join(e.globalClaude, "skilllab", "SKILL.md")); !strings.Contains(got, "another machine") {
		t.Errorf("installed %q", got)
	}
	if got := e.git(clone, "status", "--porcelain"); got != "" {
		t.Errorf("the library should have no local changes, got %q", got)
	}
}

func TestSetupNeedsASourceAndAgents(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	second := filepath.Join(filepath.Dir(e.repo), "second")
	e.git(second, "init", "--quiet")
	e.skill(second, "other", "Other.")
	e.commit(second)
	e.ok("init", "--repo", second)
	e.fails("choose one with --source", "setup")
	if _, err := os.Stat(e.globalClaude); err == nil {
		t.Error("a failed setup must not install anything")
	}
	e.ok("setup", "--source", second)
	e.installed(e.globalClaude, "skilllab")
}

// claudeFiles writes a settings.json and CLAUDE.md that the user already has.
func claudeFiles(e *env) (settings, notes string) {
	claude := filepath.Join(e.home, ".claude")
	settings, notes = filepath.Join(claude, "settings.json"), filepath.Join(claude, "CLAUDE.md")
	e.write(settings, `{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"keep me"}]}]}}`)
	e.write(notes, "# My rules\n\nBe brief.\n")
	return settings, notes
}

// pretend there is a terminal, and type answer at the prompt.
func pretend(t *testing.T, answer string) {
	oldIn, oldTerm := stdin, isTerminal
	stdin, isTerminal = strings.NewReader(answer), func() bool { return true }
	t.Cleanup(func() { stdin, isTerminal = oldIn, oldTerm })
}

func TestSetupHookAndClaudeMD(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings, notes := claudeFiles(e)

	out := e.ok("setup", "--hook", "--claude-md", "--yes")
	for _, want := range []string{"updated", "settings.json", "CLAUDE.md", "skilllab"} {
		if !strings.Contains(out, want) {
			t.Errorf("setup should report %q, got:\n%s", want, out)
		}
	}
	got := e.read(settings)
	if !strings.Contains(got, "keep me") || !strings.Contains(got, `"model": "opus"`) || !strings.Contains(got, "skl hook session") {
		t.Errorf("settings.json should keep the user's content and add the hook:\n%s", got)
	}
	if !strings.Contains(e.read(settings+".skl-backup"), `"model":"opus"`) {
		t.Error("the original settings.json should be backed up byte for byte")
	}
	if text := e.read(notes); !strings.HasPrefix(text, "# My rules\n\nBe brief.\n") || !strings.Contains(text, "skl:begin") {
		t.Errorf("CLAUDE.md should keep the user's text and add the block:\n%s", text)
	}

	// Running it again is the refresh: nothing changes, and nothing is asked.
	if out := e.ok("setup", "--hook", "--claude-md"); strings.Contains(out, "created") || strings.Contains(out, "updated") {
		t.Errorf("a second setup should change nothing, got:\n%s", out)
	}
	if strings.Count(e.read(settings), "skl hook session") != 1 {
		t.Error("the hook should be listed once")
	}
	var res struct {
		OK    bool
		Files []struct{ Action, Path string }
	}
	if err := json.Unmarshal([]byte(e.ok("setup", "--hook", "--claude-md", "--json")), &res); err != nil || !res.OK || len(res.Files) != 2 {
		t.Errorf("setup --json should list the files: %+v, %v", res, err)
	}
}

func TestSetupAsksFirst(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings, notes := claudeFiles(e)
	before := e.read(settings)

	// No terminal and no --yes: refuse, and change nothing at all.
	e.fails("needs a yes", "setup", "--hook", "--claude-md")
	e.fails("needs a yes", "setup", "--hook", "--json")
	if e.read(settings) != before {
		t.Error("settings.json changed without a yes")
	}
	e.installed(e.globalClaude)

	// "n" at the prompt: the diff was shown, the files stay, the skill still installs.
	pretend(t, "n\n")
	out := e.ok("setup", "--hook", "--claude-md")
	for _, want := range []string{"will be updated", "+ ", "skl hook session", "skl:begin", "[y/N]", "Left your agent's files alone"} {
		if !strings.Contains(out, want) {
			t.Errorf("the prompt should show %q, got:\n%s", want, out)
		}
	}
	if e.read(settings) != before || strings.Contains(e.read(notes), "skl:") {
		t.Error("saying no should leave the files alone")
	}
	e.installed(e.globalClaude, "skilllab")

	// "y" writes them.
	pretend(t, "y\n")
	e.ok("setup", "--hook", "--claude-md")
	if !strings.Contains(e.read(settings), "skl hook session") || !strings.Contains(e.read(notes), "skl:begin") {
		t.Error("saying yes should write the files")
	}
}

func TestSetupDryRun(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings, notes := claudeFiles(e)
	before := e.read(settings)

	out := e.ok("setup", "--hook", "--claude-md", "--dry-run")
	for _, want := range []string{"would be updated", "+ ", "skl hook session", "skl:begin"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run should show %q, got:\n%s", want, out)
		}
	}
	var res struct {
		DryRun bool `json:"dry_run"`
		Files  []struct{ Action, Diff string }
	}
	if err := json.Unmarshal([]byte(e.ok("setup", "--hook", "--dry-run", "--json")), &res); err != nil || !res.DryRun || len(res.Files) != 1 || res.Files[0].Diff == "" {
		t.Errorf("dry run --json: %+v, %v", res, err)
	}
	if e.read(settings) != before || strings.Contains(e.read(notes), "skl:") {
		t.Error("a dry run changed a file")
	}
	e.installed(e.globalClaude)
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("a dry run wrote a backup")
	}
}

func TestSetupShow(t *testing.T) {
	e := newEnv(t)
	// Works before anything is set up, and changes nothing.
	if out := e.ok("setup", "--show"); strings.Contains(out, "[ok]") || !strings.Contains(out, "[--] session hook") {
		t.Errorf("show on a new machine:\n%s", out)
	}
	e.installed(e.globalClaude)

	e.remote()
	e.ok("setup", "--hook", "--claude-md", "--yes")
	out := e.ok("setup", "--show")
	if strings.Contains(out, "[--]") || strings.Count(out, "[ok]") != 4 {
		t.Errorf("show after a full setup:\n%s", out)
	}
	var res struct {
		OK        bool
		ClaudeDir string `json:"claude_dir"`
	}
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK || res.ClaudeDir != filepath.Join(e.home, ".claude") {
		t.Errorf("show --json: %+v, %v", res, err)
	}
}

func TestSetupUninstall(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings, notes := claudeFiles(e)
	originalNotes := e.read(notes)
	e.ok("setup", "--hook", "--claude-md", "--yes")

	// Just the hook: the note and the skill stay.
	e.ok("setup", "--uninstall", "--hook", "--yes")
	if strings.Contains(e.read(settings), "skl hook session") || !strings.Contains(e.read(settings), "keep me") {
		t.Errorf("the hook should go and the user's hook stay:\n%s", e.read(settings))
	}
	if !strings.Contains(e.read(notes), "skl:begin") {
		t.Error("--uninstall --hook should keep the note")
	}
	e.installed(e.globalClaude, "skilllab")

	// Everything else, but "n" at the prompt cancels all of it.
	e.ok("setup", "--hook", "--yes")
	e.fails("needs a yes", "setup", "--uninstall")
	pretend(t, "n\n")
	if out := e.ok("setup", "--uninstall"); !strings.Contains(out, "Nothing removed") {
		t.Errorf("saying no should cancel the uninstall:\n%s", out)
	}
	e.installed(e.globalClaude, "skilllab")
	if !strings.Contains(e.read(settings), "skl hook session") {
		t.Error("saying no should keep the hook")
	}
	isTerminal = func() bool { return false }
	e.ok("setup", "--uninstall", "--yes")
	if e.read(notes) != originalNotes {
		t.Errorf("CLAUDE.md should be back to the user's own text:\n%q", e.read(notes))
	}
	if strings.Contains(e.read(settings), "skl hook session") || !strings.Contains(e.read(settings), "keep me") {
		t.Error("the hook should be gone, the user's settings kept")
	}
	e.installed(e.globalClaude)
	e.installed(filepath.Join(e.home, ".agents", "skills"))

	// Nothing left to remove: no error, no prompt.
	e.ok("setup", "--uninstall")
	if out := e.ok("setup", "--show"); strings.Contains(out, "[ok]") {
		t.Errorf("nothing should be left:\n%s", out)
	}
}

func TestSetupLeavesUnreadableSettingsAlone(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	notes := filepath.Join(e.home, ".claude", "CLAUDE.md")
	e.write(settings, "{ not json")
	e.fails("settings.json is not plain JSON", "setup", "--hook", "--claude-md", "--yes")
	if e.read(settings) != "{ not json" {
		t.Error("an unreadable settings.json was changed")
	}
	if _, err := os.Stat(notes); err == nil {
		t.Error("nothing should be written when one of the files can't be updated")
	}
}

// A second Claude account keeps its skills, settings and notes in CLAUDE_CONFIG_DIR.
func TestSetupFollowsClaudeConfigDir(t *testing.T) {
	e := newEnv(t)
	e.remote()
	second := filepath.Join(e.home, ".claude-accounts", "work")
	t.Setenv("CLAUDE_CONFIG_DIR", second)

	e.ok("setup", "--hook", "--claude-md", "--yes")
	e.installed(filepath.Join(second, "skills"), "skilllab")
	if _, err := os.Stat(filepath.Join(e.home, ".claude")); err == nil {
		t.Error("nothing should be written to ~/.claude when CLAUDE_CONFIG_DIR is set")
	}
	for _, name := range []string{"settings.json", "CLAUDE.md"} {
		if _, err := os.Stat(filepath.Join(second, name)); err != nil {
			t.Errorf("%s should be in the second account: %v", name, err)
		}
	}
	if out := e.ok("setup", "--show"); strings.Contains(out, "[--]") {
		t.Errorf("show should look in the second account:\n%s", out)
	}
}

func TestSetupHookNeedsClaudeCode(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("Claude Code", "setup", "--hook", "--yes")
}

// skl hook session tells the agent about skl, and warns when it can't see skilllab.
func TestHookSession(t *testing.T) {
	e := newEnv(t)
	session := func() string {
		var res struct {
			Hook struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		out := e.ok("hook", "session")
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Hook.Event != "SessionStart" {
			t.Fatalf("hook output: %v\n%s", err, out)
		}
		return res.Hook.Context
	}
	if ctx := session(); !strings.Contains(ctx, "skl search") || !strings.Contains(ctx, "NOTE") || !strings.Contains(ctx, "skl setup") {
		t.Errorf("without skilllab the hook should describe skl and warn: %s", ctx)
	}
	e.remote()
	e.ok("setup")
	if ctx := session(); strings.Contains(ctx, "NOTE") {
		t.Errorf("with skilllab installed there is nothing to warn about: %s", ctx)
	}
	// A broken skl config must not break the agent's session.
	e.write(filepath.Join(e.home, ".skilllab", "config.json"), "{ broken")
	e.fails("", "list")
	session()
	// The hook looks where this Claude Code reads skills.
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "other"))
	if ctx := session(); !strings.Contains(ctx, filepath.Join(e.home, "other", "skills")) {
		t.Errorf("the warning should name the folder this Claude Code reads: %s", ctx)
	}
}

// Agents often run commands with stdin on /dev/null or a pipe; neither can answer a prompt.
func TestIsTerminalRejectsDevNullAndPipes(t *testing.T) {
	real := isTerminal // not replaced here: this test doesn't call newEnv
	old := os.Stdin
	t.Cleanup(func() { os.Stdin = old })

	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	os.Stdin = null
	if real() {
		t.Error("/dev/null is not a terminal")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	os.Stdin = r
	if real() {
		t.Error("a pipe is not a terminal")
	}
}

// Found in verification: a setup that fails must not have written the agent's files first.
func TestSetupWritesNothingWhenTheSkillStepFails(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	second := filepath.Join(filepath.Dir(e.repo), "second")
	e.git(second, "init", "--quiet")
	e.skill(second, "other", "Other.")
	e.commit(second)
	e.ok("init", "--repo", second)
	settings, notes := claudeFiles(e)
	before, beforeNotes := e.read(settings), e.read(notes)

	e.fails("choose one with --source", "setup", "--hook", "--claude-md", "--yes")
	if e.read(settings) != before || e.read(notes) != beforeNotes {
		t.Error("the agent's files were written although setup failed")
	}
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("a failed setup wrote a backup")
	}
}

// Found in verification: removing the skill needs a yes too, and shows in the preview.
func TestUninstallAsksBeforeRemovingTheSkill(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup") // the skill only: no hook or note to remove

	out := e.ok("setup", "--uninstall", "--dry-run")
	if !strings.Contains(out, "would be removed") || !strings.Contains(out, "skilllab") {
		t.Errorf("the dry run should show the skill going:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--uninstall")
	e.installed(e.globalClaude, "skilllab")

	pretend(t, "n\n")
	if out := e.ok("setup", "--uninstall"); !strings.Contains(out, "will be removed") || !strings.Contains(out, "Nothing removed") {
		t.Errorf("the prompt should list the skill, and no should keep it:\n%s", out)
	}
	e.installed(e.globalClaude, "skilllab")

	isTerminal = func() bool { return false }
	e.ok("setup", "--uninstall", "--yes")
	e.installed(e.globalClaude)
}

// Found in verification: uninstalling from a settings.json that skl created made a pointless backup.
func TestUninstallMakesNoBackup(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	e.ok("setup", "--hook", "--yes") // creates settings.json: nothing to back up
	e.ok("setup", "--uninstall", "--hook", "--yes")
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("uninstall should not write a backup")
	}
}

func TestShowRejectsOtherFlags(t *testing.T) {
	e := newEnv(t)
	for _, flag := range []string{"--hook", "--claude-md", "--yes", "--dry-run", "--uninstall"} {
		e.fails("none of the others can be", "setup", "--show", flag)
	}
}

func TestSetupRefusesNullSettings(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	e.write(settings, "null")
	e.fails("null", "setup", "--hook", "--yes")
	e.fails("null", "setup", "--hook", "--dry-run")
	if e.read(settings) != "null" {
		t.Error("settings.json was changed")
	}
}

// Found in re-verification: two libraries with skilllab failed only after the files were written.
func TestSetupWritesNothingWhenTwoLibrariesHaveTheSkill(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	second := filepath.Join(filepath.Dir(e.repo), "second")
	e.git(second, "init", "--quiet")
	e.skill(second, "skilllab", "Another copy.")
	e.commit(second)
	e.skill(e.repo, "skilllab", "One copy.")
	e.commit(e.repo)
	e.ok("init", "--repo", second)
	settings, notes := claudeFiles(e)
	before, beforeNotes := e.read(settings), e.read(notes)

	e.fails(`have a skill named "skilllab"`, "setup", "--hook", "--claude-md", "--yes", "--source", e.repo)
	if e.read(settings) != before || e.read(notes) != beforeNotes {
		t.Error("the agent's files were written although the skill couldn't be installed")
	}
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("a failed setup wrote a backup")
	}
}

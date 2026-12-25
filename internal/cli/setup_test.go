package cli

import (
	"encoding/json"
	"errors"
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
	e.ok("push")
	if !strings.Contains(e.git(bare, "ls-tree", "-r", "--name-only", "HEAD"), "skills/skilllab/SKILL.md") {
		t.Error("the skill was not published")
	}

	library := filepath.Join(clone, "skills", "skilllab", "SKILL.md")
	custom := strings.Replace(e.read(library), "# SkillLab", "# My SkillLab", 1)
	e.write(library, custom)
	e.ok("setup")
	if e.read(library) != custom || !strings.Contains(e.read(filepath.Join(e.globalClaude, "skilllab", "SKILL.md")), "# My SkillLab") {
		t.Error("setup should install the library's own copy and leave it alone")
	}

	e.ok("remove", "--global", "skilllab")
	mine := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(mine, "my own")
	e.fails("skl didn't install it", "setup", "--force")
	if e.read(mine) != "my own" {
		t.Error("a hand-made skill was changed")
	}
}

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

func claudeFiles(e *env) (settings, notes string) {
	claude := filepath.Join(e.home, ".claude")
	settings, notes = filepath.Join(claude, "settings.json"), filepath.Join(claude, "CLAUDE.md")
	e.write(settings, `{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"keep me"}]}]}}`)
	e.write(notes, "# My rules\n\nBe brief.\n")
	return settings, notes
}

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

	e.fails("needs a yes", "setup", "--hook", "--claude-md")
	e.fails("needs a yes", "setup", "--hook", "--json")
	if e.read(settings) != before {
		t.Error("settings.json changed without a yes")
	}
	e.installed(e.globalClaude)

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
	if out := e.ok("setup", "--show"); strings.Contains(out, "[ok]") || !strings.Contains(out, "[--] session hook") {
		t.Errorf("show on a new machine:\n%s", out)
	}
	e.installed(e.globalClaude)

	e.remote()
	e.ok("setup", "--hook", "--claude-md", "--yes")
	if out := e.ok("setup", "--show"); strings.Count(out, "[ok]") != 4 || !strings.Contains(out, "[--] Codex session hook") || !strings.Contains(out, "[--] Cursor session hook") || !strings.Contains(out, "[--] Qwen Code session hook") || !strings.Contains(out, "[--] Factory Droid session hook") || !strings.Contains(out, "[--] Kimi Code session hook") || strings.Contains(out, "Antigravity") {
		t.Errorf("show should report each missing hook separately:\n%s", out)
	}
	e.ok("setup", "--codex-hook", "--cursor-hook", "--qwen-hook", "--droid-hook", "--kimi-hook", "--yes")
	out := e.ok("setup", "--show")
	if strings.Contains(out, "[--]") || strings.Count(out, "[ok]") != 9 {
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

	e.ok("setup", "--uninstall", "--hook", "--yes")
	if strings.Contains(e.read(settings), "skl hook session") || !strings.Contains(e.read(settings), "keep me") {
		t.Errorf("the hook should go and the user's hook stay:\n%s", e.read(settings))
	}
	if !strings.Contains(e.read(notes), "skl:begin") {
		t.Error("--uninstall --hook should keep the note")
	}
	e.installed(e.globalClaude, "skilllab")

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
	if out := e.ok("setup", "--show"); strings.Count(out, "[ok]") != 4 {
		t.Errorf("show should look in the second account:\n%s", out)
	}
}

func TestSetupHookNeedsClaudeCode(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("Claude Code", "setup", "--hook", "--yes")
}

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
	e.write(filepath.Join(e.home, ".skilllab", "config.json"), "{ broken")
	e.fails("", "list")
	session()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "other"))
	if ctx := session(); !strings.Contains(ctx, filepath.Join(e.home, "other", "skills")) {
		t.Errorf("the warning should name the folder this Claude Code reads: %s", ctx)
	}
}

func TestIsTerminalRejectsDevNullAndPipes(t *testing.T) {
	real := isTerminal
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

func TestUninstallAsksBeforeRemovingTheSkill(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup")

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

func TestUninstallMakesNoBackup(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	e.ok("setup", "--hook", "--yes")
	e.ok("setup", "--uninstall", "--hook", "--yes")
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("uninstall should not write a backup")
	}
}

func TestShowRejectsOtherFlags(t *testing.T) {
	e := newEnv(t)
	for _, flag := range []string{"--hook", "--claude-md", "--codex-hook", "--cursor-hook", "--yes", "--dry-run", "--uninstall"} {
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

func checkSetupStopsOnConflict(t *testing.T, e *env, reason string) {
	t.Helper()
	settings, notes := claudeFiles(e)
	before, beforeNotes := e.read(settings), e.read(notes)
	e.fails(reason, "setup", "--hook", "--claude-md", "--yes")
	if e.read(settings) != before || e.read(notes) != beforeNotes {
		t.Error("the agent's files were written although the skill has a conflict")
	}
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("a failed setup wrote a backup")
	}
}

func TestSetupWritesNothingWhenAHandMadeSkillIsThere(t *testing.T) {
	e := newEnv(t)
	e.remote()
	handMade := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(handMade, "# hand-made\n")
	checkSetupStopsOnConflict(t, e, "skl didn't install it")
	if e.read(handMade) != "# hand-made\n" {
		t.Error("the hand-made skill was changed")
	}
}

func TestSetupWritesNothingWhenTheInstalledSkillWasEdited(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup")
	installed := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(installed, e.read(installed)+"edit\n")
	checkSetupStopsOnConflict(t, e, "edited since it was installed")

	settings, notes := claudeFiles(e)
	e.ok("setup", "--hook", "--claude-md", "--yes", "--force")
	if !strings.Contains(e.read(settings), "skl hook session") || !strings.Contains(e.read(notes), "skl:begin") {
		t.Error("--force should write the agent's files")
	}
	if strings.HasSuffix(e.read(installed), "edit\n") {
		t.Error("--force should replace the edited skill")
	}
}

func TestUninstallRemovesNothingWhenTheSkillWasEdited(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings, notes := claudeFiles(e)
	e.ok("setup", "--hook", "--claude-md", "--yes")
	installed := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(installed, e.read(installed)+"edit\n")
	before, beforeNotes := e.read(settings), e.read(notes)

	e.fails("edited since it was installed", "setup", "--uninstall", "--yes")
	if e.read(settings) != before || e.read(notes) != beforeNotes {
		t.Error("a stopped uninstall should leave the hook and the note")
	}
	e.ok("setup", "--uninstall", "--yes", "--force")
	e.installed(e.globalClaude)
	if strings.Contains(e.read(settings), "skl hook session") || strings.Contains(e.read(notes), "skl:begin") {
		t.Error("--force should remove everything")
	}
}

func TestSettingsBackupKeepsItsPermissions(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o640, 0o644} {
		e := newEnv(t)
		e.remote()
		settings, _ := claudeFiles(e)
		if err := os.Chmod(settings, mode); err != nil {
			t.Fatal(err)
		}
		e.ok("setup", "--hook", "--yes")
		for _, path := range []string{settings, settings + ".skl-backup"} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("%s has mode %v, want %v", filepath.Base(path), info.Mode().Perm(), mode)
			}
		}
	}
}

func TestSettingsBackupFollowsALink(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	real := filepath.Join(e.home, "dotfiles", "settings.json")
	e.write(real, "{}")
	if err := errors.Join(os.Chmod(real, 0o600), os.MkdirAll(filepath.Dir(settings), 0o755), os.Symlink(real, settings)); err != nil {
		t.Fatal(err)
	}
	e.ok("setup", "--hook", "--yes")
	info, err := os.Lstat(settings + ".skl-backup")
	if err != nil || info.Mode() != 0o600 {
		t.Errorf("the backup should be a 0600 file beside the link: %v, %v", info, err)
	}
}

func TestSetupShowChecksOnlyAgentsTurnedOn(t *testing.T) {
	e := newEnv(t)
	e.remote()
	show := func() (text string, ok bool) {
		t.Helper()
		var res struct{ OK bool }
		if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil {
			t.Fatal(err)
		}
		return e.ok("setup", "--show"), res.OK
	}

	e.ok("agents", "--global", "claude-code")
	e.ok("setup", "--hook", "--claude-md", "--yes")
	if text, ok := show(); !ok || strings.Contains(text, "Codex") {
		t.Errorf("a full setup for Claude Code alone should be ok (got %v):\n%s", ok, text)
	}
	e.ok("agents", "--global", "cursor")
	e.ok("setup", "--cursor-hook", "--yes")
	if text, ok := show(); !strings.Contains(text, "[ok] skilllab skill for Codex, Cursor, Qwen Code, Factory Droid and Kimi Code") || !strings.Contains(text, "[ok] session hook") || !ok {
		t.Errorf("show should list Cursor's skill and the hook that is still installed (got %v):\n%s", ok, text)
	}
}

func TestSetupCodexHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	hooks := filepath.Join(e.home, ".codex", "hooks.json")
	original := `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"keep me","timeout":5}]}],"Stop":[{"hooks":[{"type":"command","command":"me too"}]}]}}`
	e.write(hooks, original)
	if err := os.Chmod(hooks, 0o600); err != nil {
		t.Fatal(err)
	}

	if out := e.ok("setup", "--codex-hook", "--dry-run"); !strings.Contains(out, "would be updated") || !strings.Contains(out, "skl hook session --agent codex") {
		t.Errorf("the dry run should show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--codex-hook")
	if e.read(hooks) != original {
		t.Error("hooks.json changed without a yes")
	}

	if out := e.ok("setup", "--codex-hook", "--yes"); !strings.Contains(out, "/hooks") {
		t.Errorf("setup should say that Codex needs to trust the hook:\n%s", out)
	}
	added := e.read(hooks)
	for _, want := range []string{"keep me", "me too", `"timeout": 5`, "skl hook session --agent codex"} {
		if !strings.Contains(added, want) {
			t.Errorf("hooks.json should contain %q:\n%s", want, added)
		}
	}
	if info, err := os.Stat(hooks + ".skl-backup"); err != nil || info.Mode().Perm() != 0o600 || e.read(hooks+".skl-backup") != original {
		t.Errorf("the backup should match the original: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(e.home, ".claude")); err == nil {
		t.Error("a Codex-only setup should not write Claude Code's files")
	}
	if out := e.ok("setup", "--codex-hook"); !strings.Contains(out, "unchanged") || e.read(hooks) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on a Codex-only machine: %v, %v", res, err)
	}

	e.ok("setup", "--uninstall", "--codex-hook", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skl hook") || !strings.Contains(got, "keep me") || !strings.Contains(got, "me too") {
		t.Errorf("only skl's hook should go:\n%s", got)
	}
	e.installed(filepath.Join(e.home, ".agents", "skills"), "skilllab")
}

func TestUninstallEverythingIncludesTheCodexHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup", "--hook", "--codex-hook", "--yes")
	if out := e.ok("setup", "--uninstall", "--yes"); !strings.Contains(out, "hooks.json") {
		t.Errorf("uninstall should remove the Codex hook:\n%s", out)
	}
	if out := e.ok("setup", "--show"); strings.Contains(out, "[ok]") {
		t.Errorf("nothing should be left:\n%s", out)
	}
	e.write(filepath.Join(e.home, ".codex", "hooks.json"), "{ not json")
	if out := e.ok("setup", "--uninstall", "--yes"); strings.Contains(out, "hooks.json") {
		t.Errorf("uninstall should ignore a hooks.json without skl's hook:\n%s", out)
	}
	e.fails("hooks.json is not plain JSON", "setup", "--codex-hook", "--yes")
}

func TestSetupCodexHookFollowsCodexHome(t *testing.T) {
	e := newEnv(t)
	e.remote()
	second := filepath.Join(e.home, "codex-work")
	t.Setenv("CODEX_HOME", second)
	e.ok("setup", "--codex-hook", "--yes")
	if !strings.Contains(e.read(filepath.Join(second, "hooks.json")), "skl hook session") {
		t.Error("the hook should be in CODEX_HOME")
	}
	if _, err := os.Stat(filepath.Join(e.home, ".codex")); err == nil {
		t.Error("nothing should be written to ~/.codex when CODEX_HOME is set")
	}
}

func TestSetupCodexHookNeedsCodex(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "claude-code")
	e.fails("skl agents --global codex claude-code", "setup", "--codex-hook", "--yes")
}

func TestHookSessionForCodex(t *testing.T) {
	e := newEnv(t)
	shared := filepath.Join(e.home, ".agents", "skills")
	if out := e.ok("hook", "session", "--agent", "codex"); !strings.Contains(out, "NOTE") || !strings.Contains(out, shared) {
		t.Errorf("the warning should name the folder Codex reads:\n%s", out)
	}
	e.remote()
	e.ok("agents", "--global", "codex")
	e.ok("setup")
	if out := e.ok("hook", "session", "--agent", "codex"); strings.Contains(out, "NOTE") || !strings.Contains(out, "skl search") {
		t.Errorf("with skilllab installed there is nothing to warn about:\n%s", out)
	}
	e.fails("unknown agent", "hook", "session", "--agent", "nope")
}

func TestSetupCursorHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("skl agents --global cursor codex", "setup", "--cursor-hook", "--yes")
	e.ok("agents", "--global", "cursor")
	hooks := filepath.Join(e.home, ".cursor", "hooks.json")
	original := `{"version":1,"hooks":{"sessionStart":[{"command":"keep me","timeout":5}]}}`
	e.write(hooks, original)

	if out := e.ok("setup", "--cursor-hook", "--dry-run"); !strings.Contains(out, "would be updated") || e.read(hooks) != original {
		t.Errorf("the dry run should only show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--cursor-hook")
	if out := e.ok("setup", "--cursor-hook", "--yes"); strings.Contains(out, "/hooks in Codex") {
		t.Errorf("Cursor has no trust step:\n%s", out)
	}
	added := e.read(hooks)
	if !strings.Contains(added, "keep me") || !strings.Contains(added, "skl hook session --agent cursor") || e.read(hooks+".skl-backup") != original {
		t.Errorf("the user's hook should stay and the original be backed up:\n%s", added)
	}
	if out := e.ok("setup", "--cursor-hook"); !strings.Contains(out, "unchanged") || e.read(hooks) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	for _, other := range []string{".claude", ".codex"} {
		if _, err := os.Stat(filepath.Join(e.home, other)); err == nil {
			t.Errorf("a Cursor-only setup should not write %s", other)
		}
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on a Cursor-only machine: %v, %v", res, err)
	}

	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skl hook") || !strings.Contains(got, "keep me") {
		t.Errorf("uninstall should remove only skl's hook:\n%s", got)
	}
}

func TestHookSessionForCursor(t *testing.T) {
	e := newEnv(t)
	var res map[string]string
	if err := json.Unmarshal([]byte(e.ok("hook", "session", "--agent", "cursor")), &res); err != nil || len(res) != 1 {
		t.Fatalf("Cursor reads one flat object: %v, %v", res, err)
	}
	if context := res["additional_context"]; !strings.Contains(context, "skl search") || !strings.Contains(context, filepath.Join(e.home, ".agents", "skills")) {
		t.Errorf("the hook should describe skl and warn about the missing skill: %s", context)
	}
}

func TestSetupQwenHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("skl agents --global qwen codex", "setup", "--qwen-hook", "--yes")
	e.ok("agents", "--global", "qwen")
	settings := filepath.Join(e.home, ".qwen", "settings.json")
	original := `{"model":{"name":"qwen3-coder"},"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"keep me","timeout":5}]}]}}`
	e.write(settings, original)

	if out := e.ok("setup", "--qwen-hook", "--dry-run"); !strings.Contains(out, "would be updated") || !strings.Contains(out, "skl hook session --agent qwen") || e.read(settings) != original {
		t.Errorf("the dry run should only show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--qwen-hook")
	if out := e.ok("setup", "--qwen-hook", "--yes"); strings.Contains(out, "/hooks in Codex") {
		t.Errorf("Qwen Code's user hooks need no trust step:\n%s", out)
	}
	added := e.read(settings)
	for _, want := range []string{"keep me", `"timeout": 5`, "qwen3-coder", "skl hook session --agent qwen"} {
		if !strings.Contains(added, want) {
			t.Errorf("settings.json should contain %q:\n%s", want, added)
		}
	}
	if e.read(settings+".skl-backup") != original {
		t.Error("the original settings.json should be backed up")
	}
	for _, other := range []string{".claude", ".codex", ".cursor"} {
		if _, err := os.Stat(filepath.Join(e.home, other)); err == nil {
			t.Errorf("a Qwen-only setup should not write %s", other)
		}
	}
	e.installed(filepath.Join(e.home, ".agents", "skills"), "skilllab")
	if out := e.ok("setup", "--qwen-hook"); !strings.Contains(out, "unchanged") || e.read(settings) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on a Qwen-only machine: %v, %v", res, err)
	}

	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(settings); strings.Contains(got, "skl hook") || !strings.Contains(got, "keep me") || !strings.Contains(got, "qwen3-coder") {
		t.Errorf("uninstall should remove only skl's hook:\n%s", got)
	}
}

func TestSetupQwenHookFollowsQwenHome(t *testing.T) {
	e := newEnv(t)
	e.remote()
	second := filepath.Join(e.home, "qwen-work")
	t.Setenv("QWEN_HOME", second)
	e.ok("setup", "--qwen-hook", "--yes")
	if !strings.Contains(e.read(filepath.Join(second, "settings.json")), "skl hook session --agent qwen") {
		t.Error("the hook should be in QWEN_HOME")
	}
	if _, err := os.Stat(filepath.Join(e.home, ".qwen")); err == nil {
		t.Error("nothing should be written to ~/.qwen when QWEN_HOME is set")
	}
}

func TestHookSessionForQwen(t *testing.T) {
	e := newEnv(t)
	var res struct {
		HookSpecificOutput struct {
			HookEventName     string
			AdditionalContext string
		}
	}
	if err := json.Unmarshal([]byte(e.ok("hook", "session", "--agent", "qwen")), &res); err != nil || res.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Fatalf("Qwen Code reads the same JSON as Claude Code: %+v, %v", res, err)
	}
	if context := res.HookSpecificOutput.AdditionalContext; !strings.Contains(context, "NOTE") || !strings.Contains(context, filepath.Join(e.home, ".agents", "skills")) {
		t.Errorf("the warning should name the folder Qwen Code reads: %s", context)
	}
}

func TestSetupDroidHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("skl agents --global droid codex", "setup", "--droid-hook", "--yes")
	e.ok("agents", "--global", "droid")
	hooks := filepath.Join(e.home, ".factory", "hooks.json")
	original := `{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"keep me","timeout":5}]}]}`
	e.write(hooks, original)

	if out := e.ok("setup", "--droid-hook", "--dry-run"); !strings.Contains(out, "would be updated") || !strings.Contains(out, "skl hook session --agent droid") || e.read(hooks) != original {
		t.Errorf("the dry run should only show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--droid-hook")
	e.ok("setup", "--droid-hook", "--yes")
	added := e.read(hooks)
	if !strings.Contains(added, "keep me") || !strings.Contains(added, "skl hook session --agent droid") || strings.Contains(added, `"hooks": {`) || e.read(hooks+".skl-backup") != original {
		t.Errorf("the hook should join the user's at the top level, and the original be backed up:\n%s", added)
	}
	if _, err := os.Stat(filepath.Join(e.home, ".factory", "settings.json")); err == nil {
		t.Error("setup should leave Droid's settings.json alone")
	}
	e.installed(filepath.Join(e.home, ".agents", "skills"), "skilllab")
	if out := e.ok("setup", "--droid-hook"); !strings.Contains(out, "unchanged") || e.read(hooks) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on a Droid-only machine: %v, %v", res, err)
	}

	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skl hook") || !strings.Contains(got, "keep me") {
		t.Errorf("uninstall should remove only skl's hook:\n%s", got)
	}
}

func TestHookSessionForDroid(t *testing.T) {
	e := newEnv(t)
	out := e.ok("hook", "session", "--agent", "droid")
	if !strings.Contains(out, `"hookEventName":"SessionStart"`) || !strings.Contains(out, filepath.Join(e.home, ".agents", "skills")) {
		t.Errorf("Droid reads the same JSON as Claude Code, and the warning should name ~/.agents/skills:\n%s", out)
	}
}

func TestSetupKimiHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("skl agents --global kimi codex", "setup", "--kimi-hook", "--yes")
	e.ok("agents", "--global", "kimi")
	config := filepath.Join(e.home, ".kimi-code", "config.toml")
	original := "# my settings\ndefault_model = \"kimi-k2\"\n"
	e.write(config, original)

	if out := e.ok("setup", "--kimi-hook", "--dry-run"); !strings.Contains(out, "would be updated") || !strings.Contains(out, "skl hook session --agent kimi") || e.read(config) != original {
		t.Errorf("the dry run should only show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--kimi-hook")
	e.ok("setup", "--kimi-hook", "--yes")
	added := e.read(config)
	if !strings.HasPrefix(added, original) || !strings.Contains(added, "skl hook session --agent kimi") || e.read(config+".skl-backup") != original {
		t.Errorf("the hook should follow the user's text, and the original be backed up:\n%s", added)
	}
	e.installed(filepath.Join(e.home, ".agents", "skills"), "skilllab")
	if out := e.ok("setup", "--kimi-hook"); !strings.Contains(out, "unchanged") || e.read(config) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on a Kimi-only machine: %v, %v", res, err)
	}
	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(config); got != original {
		t.Errorf("uninstall should leave only the user's text:\n%q", got)
	}
	e.write(config, "hooks = []\n")
	e.fails("rather than [[hooks]]", "setup", "--kimi-hook", "--yes")
}

func TestSetupKimiHookFollowsKimiCodeHome(t *testing.T) {
	e := newEnv(t)
	e.remote()
	second := filepath.Join(e.home, "kimi-work")
	t.Setenv("KIMI_CODE_HOME", second)
	e.ok("setup", "--kimi-hook", "--yes")
	if !strings.Contains(e.read(filepath.Join(second, "config.toml")), "skl hook session --agent kimi") {
		t.Error("the hook should be in KIMI_CODE_HOME")
	}
	if _, err := os.Stat(filepath.Join(e.home, ".kimi-code")); err == nil {
		t.Error("nothing should be written to ~/.kimi-code when KIMI_CODE_HOME is set")
	}
}

func TestAntigravityIsOptIn(t *testing.T) {
	e := newEnv(t)
	if out := e.ok("agents", "--global"); !strings.Contains(out, "antigravity  off") || !strings.Contains(out, "qwen         on") {
		t.Errorf("a new machine should leave only Antigravity off:\n%s", out)
	}
	e.remote()
	e.ok("agents", "--global", "antigravity")
	e.ok("add", "--global", "k8s-debug")
	e.installed(filepath.Join(e.home, ".gemini", "config", "skills"), "k8s-debug")
	e.ok("add", "go-review")
	e.installed(filepath.Join(e.project, ".agents", "skills"), "go-review")
}

func TestSetupAntigravityHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.fails("skl agents --global antigravity", "setup", "--antigravity-hook", "--yes")
	e.ok("agents", "--global", "antigravity")
	hooks := filepath.Join(e.home, ".gemini", "config", "hooks.json")
	original := `{"my-linter":{"PostToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./lint.sh"}]}]}}`
	e.write(hooks, original)

	if out := e.ok("setup", "--antigravity-hook", "--dry-run"); !strings.Contains(out, "would be updated") || !strings.Contains(out, "skl hook session --agent antigravity") || e.read(hooks) != original {
		t.Errorf("the dry run should only show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--antigravity-hook")
	e.ok("setup", "--antigravity-hook", "--yes")
	added := e.read(hooks)
	if !strings.Contains(added, "./lint.sh") || !strings.Contains(added, `"skilllab": {`) || e.read(hooks+".skl-backup") != original {
		t.Errorf("skl's named hook should join the user's, and the original be backed up:\n%s", added)
	}
	e.installed(filepath.Join(e.home, ".gemini", "config", "skills"), "skilllab")
	if _, err := os.Stat(filepath.Join(e.home, ".agents")); err == nil {
		t.Error("an Antigravity-only setup should not write ~/.agents")
	}
	if out := e.ok("setup", "--antigravity-hook"); !strings.Contains(out, "unchanged") || e.read(hooks) != added {
		t.Errorf("a second setup should change nothing:\n%s", out)
	}
	var res struct{ OK bool }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &res); err != nil || !res.OK {
		t.Errorf("show should be ok on an Antigravity-only machine: %v, %v", res, err)
	}
	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skilllab") || !strings.Contains(got, "./lint.sh") {
		t.Errorf("uninstall should remove only skl's hook:\n%s", got)
	}
	e.write(hooks, `{"skilllab":{"SessionStart":[{"type":"command","command":"./mine.sh"}]}}`)
	e.fails("that skl didn't add", "setup", "--antigravity-hook", "--yes")
}

func TestHookSessionForAntigravity(t *testing.T) {
	e := newEnv(t)
	var res struct {
		InjectSteps []struct {
			SystemMessage struct{ SystemMessage string }
		}
	}
	if err := json.Unmarshal([]byte(e.ok("hook", "session", "--agent", "antigravity")), &res); err != nil || len(res.InjectSteps) != 1 {
		t.Fatalf("Antigravity reads injectSteps: %+v, %v", res, err)
	}
	if context := res.InjectSteps[0].SystemMessage.SystemMessage; !strings.Contains(context, "skl search") || !strings.Contains(context, filepath.Join(e.home, ".gemini", "config", "skills")) {
		t.Errorf("the hook should describe skl and name Antigravity's global folder: %s", context)
	}
}

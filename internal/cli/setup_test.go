package cli

import (
	"encoding/json"
	"os"
	"os/exec"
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

func TestSetupHookAndClaudeMD(t *testing.T) {
	e := newEnv(t)
	e.remote()
	claude := filepath.Join(e.home, ".claude")
	script := filepath.Join(e.home, ".skilllab", "hooks", "session.sh")
	settings := filepath.Join(claude, "settings.json")
	notes := filepath.Join(claude, "CLAUDE.md")
	e.write(settings, `{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"keep me"}]}]}}`)
	e.write(notes, "# My rules\n\nBe brief.\n")

	out := e.ok("setup", "--hook", "--claude-md")
	for _, want := range []string{"created", "session.sh", "updated", "settings.json", "CLAUDE.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("setup should report %q, got:\n%s", want, out)
		}
	}
	if info, err := os.Stat(script); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("the hook script should exist and be executable: %v", err)
	}
	got := e.read(settings)
	if !strings.Contains(got, "keep me") || !strings.Contains(got, `"model": "opus"`) || !strings.Contains(got, "session.sh") {
		t.Errorf("settings.json should keep the user's content and add the hook:\n%s", got)
	}
	if !strings.Contains(e.read(settings+".skl-backup"), `"model":"opus"`) {
		t.Error("the original settings.json should be backed up byte for byte")
	}
	if text := e.read(notes); !strings.HasPrefix(text, "# My rules\n\nBe brief.\n") || !strings.Contains(text, "skl:begin") {
		t.Errorf("CLAUDE.md should keep the user's text and add the block:\n%s", text)
	}

	// Running it again is the refresh: nothing changes, and a stale script is replaced.
	if out := e.ok("setup", "--hook", "--claude-md"); strings.Contains(out, "created") || strings.Contains(out, "updated") {
		t.Errorf("a second setup should change nothing, got:\n%s", out)
	}
	e.write(script, "old script")
	if out := e.ok("setup", "--hook"); !strings.Contains(out, "updated") || e.read(script) == "old script" {
		t.Errorf("setup should refresh an outdated script, got:\n%s", out)
	}
	if strings.Count(e.read(settings), "session.sh") != 1 {
		t.Error("the hook should be listed once")
	}

	var res struct {
		OK    bool
		Files []struct{ Action, Path string }
	}
	if err := json.Unmarshal([]byte(e.ok("setup", "--hook", "--claude-md", "--json")), &res); err != nil || !res.OK || len(res.Files) != 3 {
		t.Errorf("setup --json should list the files: %+v, %v", res, err)
	}
}

func TestSetupLeavesUnreadableSettingsAlone(t *testing.T) {
	e := newEnv(t)
	e.remote()
	settings := filepath.Join(e.home, ".claude", "settings.json")
	e.write(settings, "{ not json")
	e.fails("settings.json is not plain JSON", "setup", "--hook")
	if e.read(settings) != "{ not json" {
		t.Error("an unreadable settings.json was changed")
	}
	if _, err := os.Stat(filepath.Join(e.home, ".skilllab", "hooks", "session.sh")); err == nil {
		t.Error("nothing should be written when settings.json can't be updated")
	}
}

// A second Claude account keeps its skills, settings and notes in CLAUDE_CONFIG_DIR.
func TestSetupFollowsClaudeConfigDir(t *testing.T) {
	e := newEnv(t)
	e.remote()
	second := filepath.Join(e.home, ".claude-accounts", "work")
	t.Setenv("CLAUDE_CONFIG_DIR", second)

	e.ok("setup", "--hook", "--claude-md")
	e.installed(filepath.Join(second, "skills"), "skilllab")
	if _, err := os.Stat(filepath.Join(e.home, ".claude")); err == nil {
		t.Error("nothing should be written to ~/.claude when CLAUDE_CONFIG_DIR is set")
	}
	for _, name := range []string{"settings.json", "CLAUDE.md"} {
		if _, err := os.Stat(filepath.Join(second, name)); err != nil {
			t.Errorf("%s should be in the second account: %v", name, err)
		}
	}
}

func TestSetupHookNeedsClaudeCode(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	e.fails("Claude Code", "setup", "--hook")
}

// The installed script tells the agent about skl, and says so when it can't see skilllab.
func TestSessionHookScript(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup", "--hook")
	script := filepath.Join(e.home, ".skilllab", "hooks", "session.sh")

	bin := filepath.Join(e.home, "bin")
	e.write(filepath.Join(bin, "skl"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(bin, "skl"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(configDir string) string {
		cmd := exec.Command("sh", script)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + e.home, "CLAUDE_CONFIG_DIR=" + configDir}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("hook failed: %v\n%s", err, out)
		}
		var res struct {
			HookSpecificOutput struct{ HookEventName, AdditionalContext string }
		}
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatalf("hook output is not JSON: %v\n%s", err, out)
		}
		if res.HookSpecificOutput.HookEventName != "SessionStart" {
			t.Errorf("wrong event: %+v", res)
		}
		return res.HookSpecificOutput.AdditionalContext
	}

	if ctx := run(filepath.Join(e.home, ".claude")); !strings.Contains(ctx, "skl search") || strings.Contains(ctx, "NOTE") {
		t.Errorf("with skilllab installed the hook should only describe skl: %s", ctx)
	}
	if ctx := run(filepath.Join(e.home, "elsewhere")); !strings.Contains(ctx, "NOTE") || !strings.Contains(ctx, "skl setup") {
		t.Errorf("without skilllab the hook should warn: %s", ctx)
	}
}

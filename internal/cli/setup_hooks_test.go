package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hookFiles(e *env) map[string]string {
	return map[string]string{
		"claude-code": filepath.Join(e.home, ".claude", "settings.json"),
		"codex":       filepath.Join(e.home, ".codex", "hooks.json"),
		"cursor":      filepath.Join(e.home, ".cursor", "hooks.json"),
		"qwen":        filepath.Join(e.home, ".qwen", "settings.json"),
		"droid":       filepath.Join(e.home, ".factory", "hooks.json"),
		"kimi":        filepath.Join(e.home, ".kimi-code", "config.toml"),
		"antigravity": filepath.Join(e.home, ".gemini", "config", "hooks.json"),
	}
}

func hasSklHook(path string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), "skl hook session")
}

func (e *env) shortPathForTest(path string) string {
	relative, _ := filepath.Rel(e.home, path)
	return filepath.Join("~", relative)
}

func TestSetupHooksForEveryAgent(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "claude-code", "codex", "cursor", "qwen", "droid", "kimi", "antigravity")
	files := hookFiles(e)

	out := e.ok("setup", "--hooks", "all", "--dry-run")
	for agent, path := range files {
		if !strings.Contains(out, path) && !strings.Contains(out, e.shortPathForTest(path)) {
			t.Errorf("the preview should list %s's %s:\n%s", agent, path, out)
		}
		if hasSklHook(path) {
			t.Errorf("--dry-run wrote %s", path)
		}
	}
	e.fails("needs a yes", "setup", "--hooks", "all")

	pretend(t, "y\n")
	out = e.ok("setup", "--hooks", "all")
	if strings.Count(out, "Make these changes?") != 1 {
		t.Errorf("setup should ask once:\n%s", out)
	}
	for agent, path := range files {
		if !hasSklHook(path) {
			t.Errorf("no %s hook in %s", agent, path)
		}
	}
	isTerminal = func() bool { return false }
	var show struct{ Checks []setupCheck }
	if err := json.Unmarshal([]byte(e.ok("setup", "--show", "--json")), &show); err != nil {
		t.Fatal(err)
	}
	hooksShown := 0
	for _, check := range show.Checks {
		if strings.Contains(check.Name, "session hook") {
			hooksShown++
			if !check.OK {
				t.Errorf("--show reports %s missing", check.Name)
			}
		}
	}
	if hooksShown != len(files) {
		t.Errorf("--show listed %d hooks, want %d", hooksShown, len(files))
	}

	e.ok("setup", "--uninstall", "--hooks", "all", "--yes")
	for agent, path := range files {
		if hasSklHook(path) {
			t.Errorf("the %s hook is still in %s", agent, path)
		}
	}
	e.installed(e.globalClaude, "skilllab")
	e.fails("nothing to remove", "setup", "--uninstall", "--hooks", "all", "--yes")
}

func TestSetupHooksOnlyAgentsTurnedOn(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "codex")
	files := hookFiles(e)
	e.ok("setup", "--hooks", "all", "--yes")
	if !hasSklHook(files["codex"]) || hasSklHook(files["claude-code"]) || hasSklHook(files["cursor"]) || hasSklHook(files["qwen"]) || hasSklHook(files["droid"]) || hasSklHook(files["kimi"]) || hasSklHook(files["antigravity"]) {
		t.Error("--hooks all should cover only the agents that are turned on")
	}
}

func TestSetupHooksNamed(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("agents", "--global", "claude-code", "codex", "cursor")
	files := hookFiles(e)
	e.ok("setup", "--hooks", "codex,cursor", "--yes")
	if !hasSklHook(files["codex"]) || !hasSklHook(files["cursor"]) || hasSklHook(files["claude-code"]) {
		t.Error("--hooks codex,cursor should add only those two")
	}
	e.ok("setup", "--uninstall", "--hooks", "cursor", "--yes")
	if !hasSklHook(files["codex"]) || hasSklHook(files["cursor"]) {
		t.Error("--uninstall --hooks cursor should remove only Cursor's hook")
	}
	e.fails(`unknown agent "vim"`, "setup", "--hooks", "vim")
	e.fails("not both", "setup", "--hooks", "all,codex")
	e.ok("agents", "--global", "codex")
	e.fails("isn't turned on", "setup", "--hooks", "cursor", "--yes")
	e.fails("needs an argument", "setup", "--hooks")
}

package target

import (
	"path/filepath"
	"testing"
)

func TestClaudeDirFollowsTheEnvironment(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if got, want := Path(home, true, "claude-code"), filepath.Join(home, ".claude", "skills"); got != want {
		t.Errorf("default global path %s, want %s", got, want)
	}
	if got := ClaudeDir(home); got != filepath.Join(home, ".claude") {
		t.Errorf("default dir %s", got)
	}

	second := filepath.Join(home, ".claude-accounts", "work")
	t.Setenv("CLAUDE_CONFIG_DIR", second)
	if got, want := Path(home, true, "claude-code"), filepath.Join(second, "skills"); got != want {
		t.Errorf("global path %s, want %s", got, want)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "~/other")
	if got, want := ClaudeDir(home), filepath.Join(home, "other"); got != want {
		t.Errorf("~ not expanded: %s, want %s", got, want)
	}

	// Only Claude Code's global folder moves.
	if got, want := Path(home, true, "codex"), filepath.Join(home, ".agents", "skills"); got != want {
		t.Errorf("codex path %s, want %s", got, want)
	}
	project := filepath.Join(home, "app")
	if got, want := Path(project, false, "claude-code"), filepath.Join(project, ".claude", "skills"); got != want {
		t.Errorf("project path %s, want %s", got, want)
	}
}

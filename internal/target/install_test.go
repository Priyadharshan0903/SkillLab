package target

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplyPreflightsAllInstallFolders(t *testing.T) {
	root := t.TempDir()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("demo"), 0o644); err != nil {
		t.Fatal(err)
	}
	var actions []Action
	for _, agent := range []string{".claude", ".agents"} {
		path := filepath.Join(root, agent, "skills", "demo")
		actions = append(actions, Action{Kind: Installed, Skill: "demo", Path: path, from: src})
	}
	// A file blocking the second skills directory also fails when run as root.
	blocker := filepath.Join(root, ".agents", "skills")
	if err := os.Mkdir(filepath.Dir(blocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(actions); err == nil {
		t.Fatal("expected the second destination to fail")
	}
	if _, err := os.Lstat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("first destination was left behind: %v", err)
	}
	if data, err := os.ReadFile(blocker); err != nil || string(data) != "keep" {
		t.Fatalf("blocking file changed: %q, %v", data, err)
	}
}

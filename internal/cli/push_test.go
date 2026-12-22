package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func publishedIndex(t *testing.T, e *env, bare string) map[string]string {
	t.Helper()
	var idx struct {
		Skills []struct{ Name, Description string }
	}
	if err := json.Unmarshal([]byte(e.git(bare, "show", "HEAD:index.json")), &idx); err != nil {
		t.Fatal(err)
	}
	descriptions := map[string]string{}
	for _, s := range idx.Skills {
		descriptions[s.Name] = s.Description
	}
	return descriptions
}

func TestPushOnlyNamedSkill(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	e.skill(clone, "go-review", "Review Go changes, finished.")
	e.skill(clone, "k8s-debug", "Debug pods, half done.")
	e.ok("new", "draft")

	out := e.ok("push", "go-review")
	leftOut := out[strings.Index(out, "not published"):]
	if !strings.Contains(out, "Pushed: go-review") || !strings.Contains(leftOut, "k8s-debug") || !strings.Contains(leftOut, "draft") {
		t.Errorf("push = %q", out)
	}
	files := e.git(bare, "ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains(files, "skills/draft") {
		t.Error("the draft was published")
	}
	published := publishedIndex(t, e, bare)
	if published["go-review"] != "Review Go changes, finished." || published["k8s-debug"] != "Debug pods." || len(published) != 2 {
		t.Errorf("published index = %v", published)
	}
	if !strings.Contains(e.read(filepath.Join(clone, "skills", "k8s-debug", "SKILL.md")), "half done") {
		t.Error("the unpublished edit was lost")
	}
	if _, err := os.Stat(filepath.Join(clone, "skills", "draft", "SKILL.md")); err != nil {
		t.Error("the draft was lost:", err)
	}
	if status := e.git(clone, "status", "--porcelain", "--", "skills"); !strings.Contains(status, "k8s-debug") || !strings.Contains(status, "draft") {
		t.Errorf("other edits should stay uncommitted, status:\n%s", status)
	}

	if worktrees := strings.Count(strings.TrimSpace(e.git(clone, "worktree", "list")), "\n"); worktrees != 0 {
		t.Errorf("push left %d extra worktrees", worktrees)
	}

	out = e.ok("push", "k8s-debug", "--json")
	var report struct {
		Skills  []string
		LeftOut []string `json:"left_out"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Skills) != 1 || report.Skills[0] != "k8s-debug" || len(report.LeftOut) != 1 || report.LeftOut[0] != "draft" {
		t.Errorf("push --json = %s", out)
	}
}

func TestPushNamedSkillMistakes(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	before := e.git(bare, "rev-parse", "HEAD")
	e.fails("no skill named \"nope\"", "push", "nope")
	e.fails("k8s-debug has no changes to publish", "push", "k8s-debug")
	e.skill(clone, "go-review", "Review Go changes, again.")
	e.write(filepath.Join(clone, "skills", "go-review", ".env"), "TOKEN=x\n")
	e.fails("look like they hold secrets", "push", "go-review")
	if e.git(bare, "rev-parse", "HEAD") != before {
		t.Error("a failed push changed the remote")
	}
}

func TestPushNamedSkillChecksOnlyThatSkill(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	e.ok("new", "unfinished")
	e.write(filepath.Join(clone, "skills", "unfinished", ".env"), "TOKEN=x\n")
	e.skill(clone, "go-review", "Review Go changes, finished.")
	e.fails("description is empty", "push")
	e.ok("push", "go-review")
	if published := publishedIndex(t, e, bare); published["go-review"] != "Review Go changes, finished." {
		t.Errorf("published index = %v", published)
	}
}

func TestPushNamedDeletedSkill(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	if err := os.RemoveAll(filepath.Join(clone, "skills", "k8s-debug")); err != nil {
		t.Fatal(err)
	}
	e.ok("push", "k8s-debug")
	if strings.Contains(e.git(bare, "ls-tree", "-r", "--name-only", "HEAD"), "k8s-debug") {
		t.Error("the deleted skill is still published")
	}
	if published := publishedIndex(t, e, bare); len(published) != 1 {
		t.Errorf("published index = %v", published)
	}
}

func TestPushDryRun(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	e.skill(clone, "go-review", "Review Go changes, finished.")
	e.ok("new", "draft")
	remoteBefore, localBefore := e.git(bare, "rev-parse", "HEAD"), e.git(clone, "rev-parse", "HEAD")
	statusBefore := e.git(clone, "status", "--porcelain")

	out := e.ok("push", "go-review", "--dry-run")
	if !strings.Contains(out, "Would publish: go-review") || !strings.Contains(out, "not published: draft") {
		t.Errorf("dry run = %q", out)
	}
	if out := e.ok("push", "--dry-run"); !strings.Contains(out, "go-review") || !strings.Contains(out, "draft") {
		t.Errorf("dry run of everything = %q", out)
	}
	if e.git(bare, "rev-parse", "HEAD") != remoteBefore || e.git(clone, "rev-parse", "HEAD") != localBefore || e.git(clone, "status", "--porcelain") != statusBefore {
		t.Error("--dry-run changed something")
	}
}

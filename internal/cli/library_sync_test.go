package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

// sessionContext runs the session hook and returns what it tells the agent.
func (e *env) sessionContext() string {
	e.t.Helper()
	var out struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(e.ok("hook", "session")), &out); err != nil {
		e.t.Fatal(err)
	}
	return out.HookSpecificOutput.AdditionalContext
}

func hasSyncNote(context string) bool {
	return strings.Contains(context, "couldn't pull") || strings.Contains(context, "newer versions")
}

func (e *env) setPullState(state pullState) {
	e.t.Helper()
	if err := fileio.WriteJSON(filepath.Join(e.home, ".skilllab", pullStampFile), state); err != nil {
		e.t.Fatal(err)
	}
}

func TestFailedBackgroundPullIsReported(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	e.ok("hook", "refresh")
	if got := e.sessionContext(); hasSyncNote(got) {
		t.Errorf("nothing to report after a good pull: %s", got)
	}

	moved := e.repo + "-moved"
	if err := os.Rename(e.repo, moved); err != nil {
		t.Fatal(err)
	}
	e.setPullState(pullState{Tried: time.Now().Add(-time.Hour), Synced: time.Now().Add(-time.Hour)})
	if _, code := e.run("hook", "refresh"); code == 0 {
		t.Error("a failed pull should make hook refresh fail")
	}
	got := e.sessionContext()
	if !strings.Contains(got, "couldn't pull the skills library") || !strings.Contains(got, "last synced") || !strings.Contains(got, "skl update") {
		t.Errorf("the session should say the pull failed: %s", got)
	}

	if err := os.Rename(moved, e.repo); err != nil {
		t.Fatal(err)
	}
	e.ok("hook", "refresh")
	if got := e.sessionContext(); !strings.Contains(got, "couldn't pull") {
		t.Errorf("the pull should wait a minute before it tries again: %s", got)
	}
	e.setPullState(pullState{Tried: time.Now().Add(-2 * time.Minute), Error: "x"})
	e.ok("hook", "refresh")
	if got := e.sessionContext(); hasSyncNote(got) {
		t.Errorf("nothing to report once the pull works again: %s", got)
	}
}

func TestFailedPullIsRetriedSooner(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	a := &app{home: e.home}
	start := time.Now()
	for _, step := range []struct {
		after  time.Duration
		failed bool
		claim  bool
	}{
		{0, false, true},
		{5 * time.Minute, false, false},
		{11 * time.Minute, true, true},
		{11*time.Minute + 30*time.Second, false, false},
		{12*time.Minute + 30*time.Second, false, true},
		{20 * time.Minute, false, false},
		{23 * time.Minute, false, true},
	} {
		now := start.Add(step.after)
		if got := a.claimPull(now); got != step.claim {
			t.Fatalf("after %s: claim = %v, want %v", step.after, got, step.claim)
		}
		if step.claim {
			var err error
			if step.failed {
				err = errors.New("offline")
			}
			a.recordPull(now, err)
		}
	}
	if state := a.loadPullState(); state.Error != "" || !state.Synced.Equal(start.Add(23*time.Minute)) {
		t.Errorf("state after a good pull: %+v", state)
	}
}

func TestSessionNamesSkillsBehindTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	e.skill(e.repo, "go-review", "Review Go changes, now with races.")
	e.commit(e.repo)
	e.ok("hook", "refresh")
	if got := e.sessionContext(); hasSyncNote(got) {
		t.Errorf("without skl link the hook says nothing about the library: %s", got)
	}

	e.ok("setup", "--menus", "--yes")
	e.setPullState(pullState{})
	e.ok("hook", "refresh")
	got := e.sessionContext()
	if !strings.Contains(got, "newer versions of these installed skills: go-review.") || !strings.Contains(got, "'skl update'") {
		t.Errorf("the session should name go-review: %s", got)
	}
	if strings.Contains(e.read(filepath.Join(e.claude, "go-review", "SKILL.md")), "races") {
		t.Error("the background pull must not change installed copies")
	}
	e.ok("update")
	if got := e.sessionContext(); hasSyncNote(got) {
		t.Errorf("nothing is behind after skl update: %s", got)
	}
}

func TestPushNamesEditedCopies(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	e.ok("push")
	e.ok("add", "go-review")
	edited := filepath.Join(e.claude, "go-review", "SKILL.md")
	e.write(edited, e.read(edited)+"\nMy edit.\n")
	out := e.ok("push")
	if !strings.Contains(out, "Nothing to push.") || !strings.Contains(out, filepath.Join(".claude", "skills", "go-review")) || !strings.Contains(out, "skl import --force") {
		t.Errorf("push should point to the edited copy:\n%s", out)
	}
	var result struct {
		EditedCopies []string `json:"edited_copies"`
	}
	if err := json.Unmarshal([]byte(e.ok("push", "--json")), &result); err != nil || len(result.EditedCopies) != 1 {
		t.Errorf("push --json: %+v, %v", result, err)
	}
	if strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "My edit") {
		t.Error("push must not publish an installed copy")
	}
}

// TestBackgroundPullKeepsARebuiltIndex covers issue #40: the session hook's
// background pull uses the same pull as skl update, so a library whose
// index.json was rebuilt on this machine still syncs, and the session reports
// nothing.
func TestBackgroundPullKeepsARebuiltIndex(t *testing.T) {
	e, clone, other := twoMachines(t)
	e.ok("setup", "--menus", "--yes")
	e.ok("push")
	e.git(other, "pull", "--quiet")
	e.publishFrom(other, "pdf", "Work with PDF files.")
	e.skill(clone, "go-review", "Review Go changes, edited here.")
	e.ok("index")
	if !strings.Contains(e.git(clone, "status", "--porcelain"), "index.json") {
		t.Fatal("the test needs index.json rebuilt on this machine")
	}

	e.ok("hook", "refresh")

	if _, err := os.Stat(filepath.Join(clone, "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatal("the background pull didn't bring in the other machine's skill:", err)
	}
	if !strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "edited here") {
		t.Fatal("the background pull lost the local edit")
	}
	if state := e.loadState(); state.Error != "" {
		t.Errorf("the background pull recorded an error: %s", state.Error)
	}
	if got := e.sessionContext(); strings.Contains(got, "couldn't pull") {
		t.Errorf("the session should report nothing: %s", got)
	}
	if _, err := os.Lstat(filepath.Join(e.home, ".claude", "skills", "pdf")); err != nil {
		t.Error("the new skill should be in the menus:", err)
	}
}

func (e *env) loadState() pullState {
	e.t.Helper()
	var state pullState
	if err := fileio.ReadJSON(filepath.Join(e.home, ".skilllab", pullStampFile), &state); err != nil {
		e.t.Fatal(err)
	}
	return state
}

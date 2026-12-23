package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoMachines sets up the library on this machine and a second clone that
// stands for another machine. Both start with a published index.json.
func twoMachines(t *testing.T) (e *env, clone, other string) {
	t.Helper()
	e = newEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	other = filepath.Join(filepath.Dir(e.repo), "other-machine")
	e.git(filepath.Dir(other), "clone", "--quiet", bare, other)
	return e, clone, other
}

func (e *env) publishFrom(other, name, description string) {
	e.t.Helper()
	e.skill(other, name, description)
	if err := rebuildIndex(other); err != nil {
		e.t.Fatal(err)
	}
	e.commit(other)
	e.git(other, "push", "--quiet")
}

func TestUpdateRestoresGeneratedIndex(t *testing.T) {
	e, clone, other := twoMachines(t)
	e.publishFrom(other, "pdf", "Work with PDF files.")
	e.skill(clone, "go-review", "Review Go changes, edited here.")
	e.ok("index")

	e.ok("update")

	if _, err := os.Stat(filepath.Join(clone, "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatal("update didn't bring in the other machine's skill:", err)
	}
	if !strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "edited here") {
		t.Fatal("update lost the local edit")
	}
	built := e.read(filepath.Join(clone, "index.json"))
	if !strings.Contains(built, `"pdf"`) || !strings.Contains(built, "edited here") {
		t.Fatalf("index.json should list the new skill and the local edit:\n%s", built)
	}
}

func TestUpdateStopsWhenASkillChangedInBothPlaces(t *testing.T) {
	e, clone, other := twoMachines(t)
	e.publishFrom(other, "go-review", "Review Go changes, from the other machine.")
	e.skill(clone, "go-review", "Review Go changes, edited here.")
	e.ok("index")
	before := e.read(filepath.Join(clone, "index.json"))

	e.fails("go-review changed on this machine and in the skills repo", "update")

	if !strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "edited here") {
		t.Fatal("the local edit was lost")
	}
	if e.read(filepath.Join(clone, "index.json")) != before {
		t.Fatal("index.json changed")
	}
}

func TestUpdateFailedPullLeavesLibraryAsItWas(t *testing.T) {
	e, clone, _ := twoMachines(t)
	e.skill(clone, "go-review", "Review Go changes, edited here.")
	e.ok("index")
	before := e.read(filepath.Join(clone, "index.json"))
	bare := filepath.Join(filepath.Dir(e.repo), "remote.git")
	if err := os.Rename(bare, bare+"-offline"); err != nil {
		t.Fatal(err)
	}

	e.fails("couldn't download changes", "update")

	if e.read(filepath.Join(clone, "index.json")) != before {
		t.Fatal("index.json changed")
	}
	if !strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "edited here") {
		t.Fatal("the local edit was lost")
	}
}

func TestUpdateRestoresIndexWhenFastForwardFails(t *testing.T) {
	e, clone, other := twoMachines(t)
	e.publishFrom(other, "pdf", "Work with PDF files.")
	e.skill(clone, "k8s-debug", "Debug pods, committed here only.")
	e.commit(clone)
	e.skill(clone, "go-review", "Review Go changes, edited here.")
	e.ok("index")
	before := e.read(filepath.Join(clone, "index.json"))

	e.fails("combine them with git pull", "update")

	if e.read(filepath.Join(clone, "index.json")) != before {
		t.Fatal("index.json wasn't put back")
	}
}

func TestUpdateKeepsAnIndexThatWasNeverCommitted(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("index")
	clones, err := filepath.Glob(filepath.Join(e.home, ".skilllab", "sources", "local", "*"))
	if err != nil || len(clones) != 1 {
		t.Fatal(clones, err)
	}
	before := e.read(filepath.Join(clones[0], "index.json"))
	e.ok("update")
	if e.read(filepath.Join(clones[0], "index.json")) != before {
		t.Fatal("update changed an index.json that only exists here")
	}
}

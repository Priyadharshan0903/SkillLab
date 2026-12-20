package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Priyadharshan0903/SkillLab/internal/index"
)

func TestSearchRanksTriggerAheadOfCatalog(t *testing.T) {
	e, _ := catalogEnv(t)
	e.ok("catalog", "--write")
	var report struct{ Skills []index.Entry }
	if err := json.Unmarshal([]byte(e.ok("search", "HELLO  skl", "--json")), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Skills) == 0 || report.Skills[0].Name != "go-review" || len(report.Skills[0].Triggers) != 1 || report.Skills[0].Triggers[0] != "hello skl" {
		t.Fatalf("unexpected trigger results: %+v", report.Skills)
	}
}

func TestStatusOnUnpublishedFirstSkill(t *testing.T) {
	e := newEnv(t)
	remote := filepath.Join(e.home, "empty")
	e.git(remote, "init", "--bare")
	e.ok("init", "--repo", remote)
	e.ok("new", "first")
	dirs, err := filepath.Glob(filepath.Join(e.home, ".skilllab", "sources", "local", "*"))
	if err != nil || len(dirs) != 1 {
		t.Fatal(dirs, err)
	}
	e.skill(dirs[0], "first", "Read me.")
	e.ok("add", "first")
	if out := e.ok("status", "--json"); !strings.Contains(out, "missing_remote") && !strings.Contains(out, "unpublished") {
		t.Fatal(out)
	}
}

func TestShowTargetedSourceAndReadOnly(t *testing.T) {
	e, repo := catalogEnv(t)
	e.ok("catalog", "--write")
	old := e.read(filepath.Join(repo, "index.json"))
	if out := e.ok("show", "go-review", "--source", e.repo); !strings.Contains(out, "Review Go changes.") {
		t.Fatal(out)
	}
	e.fails("not set up", "show", "go-review", "--source", "github.com/unknown/unknown")
	if _, err := os.Stat(filepath.Join(e.project, ".skilllab.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if e.read(filepath.Join(repo, "index.json")) != old {
		t.Fatal("index changed")
	}
}

func TestCatalogBlockedIndexPreservesMeta(t *testing.T) {
	e, repo := catalogEnv(t)
	meta := filepath.Join(repo, "skills", "skilllab", "SKILL.md")
	before := e.read(meta)
	idx := filepath.Join(repo, "index.json")
	if err := os.Remove(idx); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(idx, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := e.run("catalog", "--write"); code == 0 || e.read(meta) != before {
		t.Fatalf("catalog did not fail cleanly: %s", out)
	}
}

func TestStatusShowsEditedWhenRemoteDropsAgent(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	e.write(filepath.Join(e.claude, "go-review", "SKILL.md"), "my edits")
	e.write(filepath.Join(e.repo, "skills", "go-review", "SKILL.md"), "---\nname: go-review\ndescription: Review Go changes.\nagents: [codex]\n---\n")
	e.commit(e.repo)
	if out := e.ok("status", "--json"); !strings.Contains(out, "edited") {
		t.Fatalf("edited copy not reported: %s", out)
	}
}

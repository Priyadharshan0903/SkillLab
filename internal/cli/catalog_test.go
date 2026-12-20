package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

func catalogEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := newEnv(t)
	e.write(filepath.Join(e.repo, "skills", "skilllab", "SKILL.md"), "---\nname: skilllab\ndescription: Discover skills.\ntags: [meta]\n---\n\n# Usage\n\nKeep this body.\n")
	e.write(filepath.Join(e.repo, "skills", "go-review", "SKILL.md"), "---\nname: go-review\ndescription: Review Go changes.\nmetadata:\n  triggers: [hello skl]\n---\n")
	e.commit(e.repo)
	var init struct{ Path string }
	if err := json.Unmarshal([]byte(e.ok("init", "--repo", e.repo, "--json")), &init); err != nil {
		t.Fatal(err)
	}
	e.ok("index")
	return e, init.Path
}

func TestCatalogPreviewAndRefresh(t *testing.T) {
	e, repo := catalogEnv(t)
	dir := filepath.Join(repo, "skills", "skilllab")
	path, idx := filepath.Join(dir, "SKILL.md"), filepath.Join(repo, index.FileName)
	before, oldIndex := e.read(path), e.read(idx)
	if out := e.ok("catalog"); !strings.Contains(out, "hello skl") {
		t.Fatalf("missing trigger in preview: %s", out)
	}
	var preview struct{ Description string }
	if err := json.Unmarshal([]byte(e.ok("catalog", "--json")), &preview); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.Description, "Discover skills.") || !strings.Contains(preview.Description, "hello skl") {
		t.Fatalf("unexpected description: %q", preview.Description)
	}
	if e.read(path) != before || e.read(idx) != oldIndex {
		t.Fatal("preview changed the library")
	}

	e.ok("catalog", "--write")
	e.installed(e.globalClaude)
	e.installed(e.claude)
	e.installed(e.codex)
	updated, newIndex := e.read(path), e.read(idx)
	meta, err := skill.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Description != preview.Description || !strings.HasSuffix(updated, "\n---\n\n# Usage\n\nKeep this body.\n") || strings.Join(meta.Tags, ",") != "meta" {
		t.Fatalf("unexpected meta-skill after refresh: %s", updated)
	}
	stored, err := index.Load(repo, target.Agents())
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := index.Build(repo, target.Agents())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.Skills, fresh.Skills) {
		t.Fatal("catalog left a stale index")
	}
	e.ok("catalog", "--write")
	if e.read(path) != updated || e.read(idx) != newIndex {
		t.Fatal("refresh was not idempotent")
	}

	e.skill(repo, "go-review", "Review Go changes.")
	e.ok("catalog", "--write")
	meta, err = skill.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Description != "Discover skills." {
		t.Fatalf("stale trigger after removal: %q", meta.Description)
	}
}

func TestCatalogRejectsAmbiguousTriggers(t *testing.T) {
	e, repo := catalogEnv(t)
	e.ok("catalog")
	path, idx := filepath.Join(repo, "skills", "skilllab", "SKILL.md"), filepath.Join(repo, index.FileName)
	before, oldIndex := e.read(path), e.read(idx)
	e.write(filepath.Join(repo, "skills", "k8s-debug", "SKILL.md"), "---\nname: k8s-debug\ndescription: Debug pods.\nmetadata:\n  triggers: [hello skl]\n---\n")
	if out, code := e.run("catalog", "--write"); code == 0 {
		t.Fatalf("accepted ambiguous trigger: %s", out)
	}
	if e.read(path) != before || e.read(idx) != oldIndex {
		t.Fatal("ambiguous triggers changed the library")
	}
}

func TestCatalogProtectsEditedInstall(t *testing.T) {
	e, _ := catalogEnv(t)
	e.ok("add", "-g", "skilllab")
	path := filepath.Join(e.globalClaude, "skilllab", "SKILL.md")
	e.write(path, "my edits")
	e.ok("catalog", "--write")
	if out, code := e.run("sync", "-g"); code == 0 {
		t.Fatalf("expected sync conflict: %s", out)
	}
	if e.read(path) != "my edits" {
		t.Fatal("lost edited copy")
	}
}

func TestShowWithoutInstalling(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	var out struct {
		Content string
		Scripts []string
	}
	if err := json.Unmarshal([]byte(e.ok("show", "go-review", "--json")), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Content, "Review Go changes.") || !reflect.DeepEqual(out.Scripts, []string{"scripts/lint.sh"}) {
		t.Fatal(out)
	}
	e.installed(e.claude)
	e.installed(e.codex)
	e.fails("invalid skill name", "show", "../go-review")
	e.fails("no .skilllab.json", "agents")
}

func TestCatalogLimits(t *testing.T) {
	entries := []index.Entry{{Name: "skilllab", Description: "Find skills."}, {Name: "review", Triggers: []string{"Go review", "go   review"}}}
	desc, _, err := catalogDescription(entries)
	if err != nil || strings.Count(desc, "→") != 1 {
		t.Fatal(desc, err)
	}
	for _, bad := range []string{"bad] text", strings.Repeat("x", 81), "$(echo bad)"} {
		entries[1].Triggers = []string{bad}
		if _, _, err := catalogDescription(entries); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	entries[1].Triggers = []string{"review"}
	entries[0].Description = strings.Repeat("a", 1000)
	if _, _, err := catalogDescription(entries); err == nil {
		t.Fatal("accepted oversized description")
	}
}

func TestSearchIgnoresRemovedTriggers(t *testing.T) {
	e, repo := catalogEnv(t)
	e.ok("catalog", "--write")
	e.skill(repo, "go-review", "Updated.")
	if out := e.ok("search", "hello skl", "--json"); strings.Contains(out, `"name": "go-review"`) {
		t.Fatal(out)
	}
}

func TestAddWarnsOnBlockedRegistry(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.write(filepath.Join(e.home, ".skilllab", "projects.json"), "{")
	if out := e.ok("add", "go-review", "--json"); !strings.Contains(out, `"warning"`) {
		t.Fatal(out)
	}
	e.installed(e.claude, "go-review")
	e.installed(e.codex, "go-review")
}

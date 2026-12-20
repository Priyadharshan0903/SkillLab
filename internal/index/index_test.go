package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var agents = []string{"claude-code", "codex"}

func addSkill(t *testing.T, repo, name, frontmatter string) {
	t.Helper()
	dir := filepath.Join(repo, "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\n"+frontmatter+"\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSaveOnlyWhenSkillsChange(t *testing.T) {
	repo := t.TempDir()
	addSkill(t, repo, "a", "description: one")
	save := func() bool {
		t.Helper()
		idx, err := Build(repo, agents)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := Save(repo, idx)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if !save() {
		t.Error("the first index should be written")
	}
	if save() {
		t.Error("an unchanged repo should not rewrite the index")
	}
	addSkill(t, repo, "a", "description: two")
	if !save() {
		t.Error("a changed skill should rewrite the index")
	}
}

func TestBuildReportsEveryProblem(t *testing.T) {
	repo := t.TempDir()
	addSkill(t, repo, "good", "description: fine")
	addSkill(t, repo, "empty", "description: ''")
	addSkill(t, repo, "typo", "description: d\nagents: [claude]")
	_, err := Build(repo, agents)
	if err == nil || !strings.Contains(err.Error(), "description is empty") || !strings.Contains(err.Error(), `unknown agent "claude"`) {
		t.Errorf("error = %v", err)
	}
}

func TestSearch(t *testing.T) {
	entries := []Entry{
		{Name: "k8s-debug", Description: "Debug pods and review events."},
		{Name: "go-code-review", Description: "Review Go changes.", Tags: []string{"quality"}},
		{Name: "pdf", Description: "Work with PDF files."},
	}
	tests := map[string]string{
		"review":       "go-code-review k8s-debug",
		"REVIEW pods":  "k8s-debug",
		"quality":      "go-code-review",
		"pdf unicorns": "pdf",
		"unicorns":     "",
	}
	for query, want := range tests {
		var got []string
		for _, e := range Search(entries, query) {
			got = append(got, e.Name)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("Search(%q) = %v, want %q", query, got, want)
		}
	}
}

func TestTriggerSearch(t *testing.T) {
	repo := t.TempDir()
	addSkill(t, repo, "hello-skl", "description: one")
	addSkill(t, repo, "pirate", "description: two\nmetadata:\n  triggers: [Hello SKL, ahoy matey]")
	idx, err := Build(repo, agents)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save(repo, idx); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"triggers"`) != 1 {
		t.Fatalf("unexpected trigger fields in %s", data)
	}
	idx, err = Load(repo, agents)
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"hELLo   skl": "pirate hello-skl",
		"skl hello":   "hello-skl pirate",
		"matey":       "pirate",
	} {
		var names []string
		for _, e := range Search(idx.Skills, query) {
			names = append(names, e.Name)
		}
		if strings.Join(names, " ") != want {
			t.Errorf("Search(%q) = %v, want %s", query, names, want)
		}
	}
}

func TestSourceIsNeverStored(t *testing.T) {
	repo := t.TempDir()
	content := `{"version":1,"skills":[{"name":"a","description":"one","source":5}]}`
	if err := os.WriteFile(filepath.Join(repo, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(repo, agents)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Skills[0].Source != "" {
		t.Errorf("source was read from the index: %q", loaded.Skills[0].Source)
	}
	loaded.Skills[0].Source = "github.com/o/r"
	if _, err := Save(repo, loaded); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(repo, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "github.com/o/r") {
		t.Errorf("source was written to the index:\n%s", saved)
	}
}

package cli

import (
	"encoding/json"
	"os"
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

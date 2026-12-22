package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

func (e *env) globalShared() string { return filepath.Join(e.home, ".agents", "skills") }

func (e *env) isLauncher(dir, name string, want bool) {
	e.t.Helper()
	_, err := os.Stat(filepath.Join(dir, name, skill.LauncherFile))
	if (err == nil) != want {
		e.t.Errorf("%s in %s: launcher is %v, want %v", name, dir, err == nil, want)
	}
}

func TestLinkSuggestsEverySkill(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	if out := e.ok("link"); !strings.Contains(out, "Skills suggested by name: 2") {
		t.Errorf("link: %s", out)
	}
	for _, dir := range []string{e.globalClaude, e.globalShared()} {
		e.installed(dir, "go-review", "k8s-debug")
		content := e.read(filepath.Join(dir, "go-review", "SKILL.md"))
		loaded, err := skill.Load(filepath.Join(dir, "go-review"))
		if err != nil || loaded.Description != "Review Go changes." {
			t.Errorf("launcher should be a valid skill: %v, %+v", err, loaded)
		}
		_, rest, _ := strings.Cut(content, "allowed-tools: Read(~/")
		library, _, found := strings.Cut(rest, "/**)")
		if !found || !strings.Contains(e.read(filepath.Join(e.home, library, "SKILL.md")), "Review Go changes.") {
			t.Errorf("launcher should point to the library skill:\n%s", content)
		}
		if !strings.Contains(content, "disable-model-invocation: true") || !strings.Contains(e.read(filepath.Join(dir, "go-review", "agents", "openai.yaml")), "allow_implicit_invocation: false") {
			t.Errorf("launcher should wait for the user:\n%s", content)
		}
	}
	before := e.files()
	e.ok("link")
	e.sameFiles(before)

	e.ok("unlink")
	e.installed(e.globalClaude)
	e.installed(e.globalShared())
	if strings.Contains(e.read(filepath.Join(e.home, ".skilllab", "config.json")), "launchers") {
		t.Error("an older skl can't read a config with launchers in it")
	}
}

func TestLaunchersFollowTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("link")
	e.skill(e.repo, "sql-tuning", "Tune SQL.")
	e.skill(e.repo, "go-review", "Review Go better.")
	os.RemoveAll(filepath.Join(e.repo, "skills", "k8s-debug"))
	e.commit(e.repo)
	e.ok("update")
	e.installed(e.globalClaude, "go-review", "sql-tuning")
	if !strings.Contains(e.read(filepath.Join(e.globalClaude, "go-review", "SKILL.md")), "better") {
		t.Error("the description was not refreshed")
	}
}

func TestAGlobalSkillReplacesItsLauncher(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("link")
	e.ok("add", "--global", "go-review")
	e.isLauncher(e.globalClaude, "go-review", false)
	e.installed(filepath.Join(e.globalClaude, "go-review"), ".gitignore", ".skilllab-managed", "SKILL.md", "scripts")
	e.ok("update")
	e.isLauncher(e.globalClaude, "go-review", false)
	e.isLauncher(e.globalClaude, "k8s-debug", true)
	e.ok("remove", "--global", "go-review")
	e.isLauncher(e.globalClaude, "go-review", true)
}

func TestLinkLeavesOtherSkillsAlone(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	mine := filepath.Join(e.globalClaude, "go-review", "SKILL.md")
	e.write(mine, "my own")
	e.ok("link")
	edited := filepath.Join(e.globalClaude, "k8s-debug", "SKILL.md")
	e.write(edited, "edited")
	e.ok("link")
	e.ok("unlink")
	if e.read(mine) != "my own" || e.read(edited) != "edited" {
		t.Error("link or unlink changed a skill that isn't its own")
	}
	e.installed(e.globalShared())
}

func TestLinkSkipsBrokenSkillsAndTurnedOffAgents(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.repo, "skills", "broken", "SKILL.md"), "no frontmatter")
	e.write(filepath.Join(e.repo, "skills", "only-codex", "SKILL.md"), "---\nname: only-codex\ndescription: \"Uses: colons\"\nagents: [codex]\n---\n")
	e.commit(e.repo)
	e.ok("init", "--repo", e.repo)
	if out := e.ok("link"); !strings.Contains(out, "skipped") || !strings.Contains(out, "missing frontmatter") {
		t.Errorf("link should name the broken skill: %s", out)
	}
	e.installed(e.globalClaude, "go-review", "k8s-debug")
	e.installed(e.globalShared(), "go-review", "k8s-debug", "only-codex")
}

func TestImportRefusesALauncher(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("link")
	e.fails("is a launcher", "import", "--force", filepath.Join(e.globalClaude, "go-review"))
}

func TestSessionHookRefreshesLaunchers(t *testing.T) {
	e := newEnv(t)
	started := 0
	startBackgroundRefresh = func() error { started++; return nil }
	e.ok("init", "--repo", e.repo)
	e.ok("hook", "session")
	if started != 0 {
		t.Error("without skl link the hook has nothing to refresh")
	}
	e.ok("link")
	e.ok("hook", "session")
	if started != 1 {
		t.Errorf("the hook started %d refreshes, want 1", started)
	}
	e.skill(e.repo, "sql-tuning", "Tune SQL.")
	e.commit(e.repo)
	e.ok("hook", "refresh")
	e.installed(e.globalClaude, "go-review", "k8s-debug", "sql-tuning")

	e.skill(e.repo, "too-soon", "Wait.")
	e.commit(e.repo)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "other"))
	e.ok("hook", "refresh")
	e.installed(filepath.Join(e.home, "other", "skills"), "go-review", "k8s-debug", "sql-tuning")
}

func TestUninstallRemovesLaunchers(t *testing.T) {
	e := newEnv(t)
	before := e.files()
	e.remote()
	e.ok("link")
	e.ok("hook", "refresh")
	e.ok("uninstall", "--yes")
	e.sameFiles(before)
}

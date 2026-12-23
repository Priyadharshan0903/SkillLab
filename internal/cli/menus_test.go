package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

func (e *env) globalShared() string { return filepath.Join(e.home, ".agents", "skills") }

// isLink checks whether name in dir is a menu link into the library clone.
func (e *env) isLink(dir, name string, want bool) {
	e.t.Helper()
	if got := target.IsMenuLink(filepath.Join(dir, name)); got != want {
		e.t.Errorf("%s in %s: menu link is %v, want %v", name, dir, got, want)
	}
}

func (e *env) overrides() map[string]string {
	e.t.Helper()
	var settings struct {
		SkillOverrides map[string]string `json:"skillOverrides"`
	}
	data, err := os.ReadFile(filepath.Join(e.home, ".claude", "settings.json"))
	if err != nil {
		return nil
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		e.t.Fatal(err)
	}
	return settings.SkillOverrides
}

func TestMenusPutLibrarySkillsInEveryAgentsMenu(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.home, ".claude", "settings.json"), `{"model": "opus"}`)
	e.ok("init", "--repo", e.repo)
	preview := e.ok("setup", "--menus", "--dry-run")
	if !strings.Contains(preview, "+ go-review  (link to your library)") || !strings.Contains(preview, `"go-review": "user-invocable-only"`) {
		t.Errorf("the preview should show the links and the settings change:\n%s", preview)
	}
	if target.IsMenuLink(filepath.Join(e.globalClaude, "go-review")) {
		t.Fatal("--dry-run changed something")
	}

	out := e.ok("setup", "--menus", "--yes")
	if !strings.Contains(out, "in the / and $ menus") {
		t.Errorf("setup should say the menus are on:\n%s", out)
	}
	for _, dir := range []string{e.globalClaude, e.globalShared()} {
		e.installed(dir, "go-review", "k8s-debug", "skilllab")
		e.isLink(dir, "go-review", true)
		e.isLink(dir, "skilllab", false)
		if got := e.read(filepath.Join(dir, "go-review", "SKILL.md")); !strings.Contains(got, "Review Go changes.") {
			t.Errorf("the link should open the library skill, got %q", got)
		}
	}
	overrides := e.overrides()
	if overrides["go-review"] != agentcfg.MenuOnly || overrides["k8s-debug"] != agentcfg.MenuOnly || overrides["skilllab"] != "" {
		t.Errorf("skillOverrides = %v", overrides)
	}
	if !strings.Contains(e.read(filepath.Join(e.home, ".claude", "settings.json")), `"model": "opus"`) {
		t.Error("setup dropped the user's own setting")
	}
	before := e.files()
	e.ok("setup", "--menus", "--yes")
	e.ok("update")
	e.sameFiles(before)
	if strings.Contains(e.read(filepath.Join(e.home, ".skilllab", "config.json")), "menus") {
		t.Error("config.json must stay readable by an older skl")
	}
}

func TestMenusFollowTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	clone := filepath.Join(e.globalClaude, "go-review")
	e.skill(e.repo, "sql-tuning", "Tune SQL.")
	e.skill(e.repo, "go-review", "Review Go better.")
	os.RemoveAll(filepath.Join(e.repo, "skills", "k8s-debug"))
	e.commit(e.repo)
	e.ok("update")
	e.installed(e.globalClaude, "go-review", "skilllab", "sql-tuning")
	if !strings.Contains(e.read(filepath.Join(clone, "SKILL.md")), "better") {
		t.Error("the link should show the pulled version")
	}
	overrides := e.overrides()
	if overrides["sql-tuning"] != agentcfg.MenuOnly || overrides["k8s-debug"] != "" {
		t.Errorf("skillOverrides should follow the library: %v", overrides)
	}
}

func TestAGlobalSkillTakesThePlaceOfItsLink(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	library := e.read(filepath.Join(e.globalClaude, "go-review", "SKILL.md"))
	e.ok("add", "--global", "go-review")
	e.isLink(e.globalClaude, "go-review", false)
	e.installed(filepath.Join(e.globalClaude, "go-review"), ".gitignore", ".skilllab-managed", "SKILL.md", "scripts")
	if _, hidden := e.overrides()["go-review"]; hidden {
		t.Error("an installed global skill should be on in full, not hidden from Claude")
	}
	if got := e.read(filepath.Join(e.repo, "skills", "go-review", "SKILL.md")); got != library {
		t.Error("installing over the link changed the library")
	}
	e.ok("remove", "--global", "go-review")
	e.isLink(e.globalClaude, "go-review", true)
	if e.overrides()["go-review"] != agentcfg.MenuOnly {
		t.Error("the link and its override should come back")
	}
}

func TestMenusLeaveTheUsersOwnSkillsAlone(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.globalClaude, "go-review", "SKILL.md"), "my own")
	e.write(filepath.Join(e.home, ".claude", "settings.json"), `{"skillOverrides": {"k8s-debug": "off"}}`)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	e.isLink(e.globalClaude, "go-review", false)
	e.isLink(e.globalClaude, "k8s-debug", true)
	if overrides := e.overrides(); overrides["k8s-debug"] != "off" || overrides["go-review"] != "" {
		t.Errorf("setup changed the user's own entries: %v", overrides)
	}
	e.ok("setup", "--uninstall", "--menus", "--yes")
	if e.read(filepath.Join(e.globalClaude, "go-review", "SKILL.md")) != "my own" || e.overrides()["k8s-debug"] != "off" {
		t.Error("turning menus off changed what isn't skl's")
	}
	e.isLink(e.globalClaude, "k8s-debug", false)
	e.isLink(e.globalShared(), "go-review", false)
}

func TestSetupUninstallTakesMenusAway(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	e.ok("setup", "--uninstall", "--yes")
	for _, dir := range []string{e.globalClaude, e.globalShared()} {
		e.isLink(dir, "go-review", false)
	}
	if e.overrides() != nil {
		t.Errorf("skillOverrides left behind: %v", e.overrides())
	}
	if _, err := os.Stat(filepath.Join(e.home, ".skilllab", menusFile)); err == nil {
		t.Error("menus are still on")
	}
	e.installed(e.globalClaude)
	e.installed(e.globalShared())
}

func TestEditsThroughALinkArePublished(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	e.ok("setup", "--menus", "--yes")
	e.ok("push")
	linked := filepath.Join(e.globalClaude, "go-review", "SKILL.md")
	e.write(linked, e.read(linked)+"\nEdited from the menu link.\n")
	e.fails("already in your library", "import", "--force", filepath.Join(e.globalClaude, "go-review"))
	if out := e.ok("push"); !strings.Contains(out, "Pushed: go-review") {
		t.Errorf("an edit through the link is an edit to the library, so push should publish it:\n%s", out)
	}
	if !strings.Contains(e.read(filepath.Join(clone, "skills", "go-review", "SKILL.md")), "Edited from the menu link") {
		t.Error("the edit isn't in the library clone")
	}
}

func TestSessionHookKeepsMenusCurrent(t *testing.T) {
	e := newEnv(t)
	started := 0
	startBackgroundRefresh = func() error { started++; return nil }
	e.ok("init", "--repo", e.repo)
	e.ok("hook", "session")
	if started != 0 {
		t.Error("without menus the hook has nothing to refresh")
	}
	e.ok("setup", "--menus", "--yes")
	clone := filepath.Join(e.home, ".skilllab", "sources")
	e.ok("hook", "session")
	if started != 1 {
		t.Errorf("the hook started %d refreshes, want 1", started)
	}
	e.skill(e.repo, "sql-tuning", "Tune SQL.")
	e.commit(e.repo)
	e.ok("hook", "refresh")
	e.isLink(e.globalClaude, "sql-tuning", true)
	if _, err := os.Stat(clone); err != nil {
		t.Fatal(err)
	}
}

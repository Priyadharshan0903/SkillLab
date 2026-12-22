package cli

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// githubLibrary makes e.repo look like a clone of github.com/you/my-skills and
// runs skl from inside it.
func githubLibrary(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.git(e.repo, "remote", "add", "origin", "https://github.com/you/my-skills.git")
	t.Chdir(e.repo)
	return e
}

func TestMarketplaceInit(t *testing.T) {
	e := githubLibrary(t)
	out := e.ok("marketplace", "init")
	for _, want := range []string{"created", ".claude-plugin/plugin.json", ".claude-plugin/marketplace.json", "icon.png", "Add marketplace and enter: you/my-skills", "git add .claude-plugin icon.png"} {
		if !strings.Contains(out, want) {
			t.Errorf("output should mention %q:\n%s", want, out)
		}
	}
	var plugin pluginManifest
	if err := json.Unmarshal([]byte(e.read(filepath.Join(e.repo, ".claude-plugin", "plugin.json"))), &plugin); err != nil {
		t.Fatal(err)
	}
	if plugin.Name != "my-skills" || plugin.Author.Name != "you" || plugin.Icon != "./icon.png" || plugin.Version == "" {
		t.Errorf("plugin.json = %+v", plugin)
	}
	var market marketplaceManifest
	if err := json.Unmarshal([]byte(e.read(filepath.Join(e.repo, ".claude-plugin", "marketplace.json"))), &market); err != nil {
		t.Fatal(err)
	}
	if market.Name != "my-skills" || market.Owner.Name != "you" || market.Description == "" || len(market.Plugins) != 1 || market.Plugins[0].Source != "./" || market.Plugins[0].Description != "2 skills from you" {
		t.Errorf("marketplace.json = %+v", market)
	}
	icon, err := os.ReadFile(filepath.Join(e.repo, "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if config, err := png.DecodeConfig(bytes.NewReader(icon)); err != nil || config.Width != 512 || config.Height != 512 {
		t.Errorf("icon.png should be a 512x512 PNG: %+v %v", config, err)
	}
	if out := e.ok("marketplace", "init"); strings.Count(out, "unchanged") != 3 || strings.Contains(out, "git add") {
		t.Errorf("a second run should change nothing:\n%s", out)
	}
}

func TestMarketplaceInitKeepsExistingFiles(t *testing.T) {
	e := githubLibrary(t)
	plugin := filepath.Join(e.repo, ".claude-plugin", "plugin.json")
	e.write(plugin, `{"name":"mine"}`)
	if out := e.ok("marketplace", "init"); !strings.Contains(out, "skipped") {
		t.Errorf("an existing file should be skipped:\n%s", out)
	}
	if e.read(plugin) != `{"name":"mine"}` {
		t.Fatal("an existing file was changed without --force")
	}
	e.fails("needs a yes", "marketplace", "init", "--force")
	if e.read(plugin) != `{"name":"mine"}` {
		t.Fatal("--force without a yes changed the file")
	}
	pretend(t, "n\n")
	e.ok("marketplace", "init", "--force")
	if e.read(plugin) != `{"name":"mine"}` {
		t.Fatal("saying no should keep the file")
	}
	isTerminal = func() bool { return false }
	if out := e.ok("marketplace", "init", "--force", "--yes"); !strings.Contains(out, "replaced") || !strings.Contains(e.read(plugin), `"my-skills"`) {
		t.Errorf("--force --yes should replace it:\n%s", out)
	}
}

func TestMarketplaceInitDryRun(t *testing.T) {
	e := githubLibrary(t)
	out := e.ok("marketplace", "init", "--dry-run", "--json")
	var report struct {
		Marketplace string
		DryRun      bool `json:"dry_run"`
		Files       []struct{ Path, Action string }
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Marketplace != "you/my-skills" || !report.DryRun || len(report.Files) != 3 || report.Files[0].Action != "created" {
		t.Errorf("dry run = %s", out)
	}
	if _, err := os.Stat(filepath.Join(e.repo, ".claude-plugin")); !os.IsNotExist(err) {
		t.Error("--dry-run wrote files")
	}
}

func TestMarketplaceInitNeedsAnOwnerForALocalRemote(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	e.fails("pass --owner", "marketplace", "init")
	e.ok("marketplace", "init", "--owner", "me", "--name", "My Skills!")
	if got := e.read(filepath.Join(clone, ".claude-plugin", "plugin.json")); !strings.Contains(got, `"my-skills"`) || !strings.Contains(got, `"me"`) {
		t.Errorf("plugin.json = %s", got)
	}
}

func TestDefaultIconIsStable(t *testing.T) {
	first, err := defaultIcon("my-skills")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := defaultIcon("my-skills")
	other, _ := defaultIcon("team-skills")
	if !bytes.Equal(first, second) || bytes.Equal(first, other) {
		t.Error("the icon should be the same for a name and differ between names")
	}
}

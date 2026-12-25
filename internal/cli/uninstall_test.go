package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (e *env) files() map[string]string {
	e.t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(e.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(e.home, path)
		if entry.Name() == ".git" {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			found[relative] = "folder"
		} else {
			found[relative] = e.read(path)
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return found
}

func (e *env) sameFiles(before map[string]string) {
	e.t.Helper()
	after := e.files()
	for path, content := range after {
		if old, existed := before[path]; !existed {
			e.t.Errorf("%s was left behind", path)
		} else if old != content {
			e.t.Errorf("%s changed:\n%s\nwant:\n%s", path, content, old)
		}
	}
	for path := range before {
		if _, exists := after[path]; !exists {
			e.t.Errorf("%s is gone", path)
		}
	}
}

func (e *env) installEverything() {
	e.t.Helper()
	e.ok("setup", "--hook", "--claude-md", "--codex-hook", "--codex-prompt-hook", "--cursor-hook", "--qwen-hook", "--droid-hook", "--kimi-hook", "--yes")
	e.ok("agents", "--global", "claude-code", "codex", "cursor", "qwen", "droid", "kimi", "antigravity")
	e.ok("setup", "--antigravity-hook", "--yes")
	e.ok("push")
	e.ok("add", "--global", "k8s-debug")
	e.ok("add", "go-review")
}

func TestUninstallLeavesNothingBehind(t *testing.T) {
	e := newEnv(t)
	before := e.files()
	e.remote()
	e.installEverything()
	projectFile := e.read(filepath.Join(e.project, ".skilllab.json"))

	out := e.ok("uninstall", "--yes")
	if !strings.Contains(out, "To remove the program itself") {
		t.Errorf("uninstall should say how to remove the program:\n%s", out)
	}
	before[filepath.Join("code", "app", ".skilllab.json")] = projectFile
	e.sameFiles(before)

	if out := e.ok("uninstall"); !strings.Contains(out, "Found nothing to remove") {
		t.Errorf("a second uninstall should find nothing:\n%s", out)
	}
	e.sameFiles(before)
}

func TestUninstallKeepsWhatIsYours(t *testing.T) {
	e := newEnv(t)
	settings, notes := claudeFiles(e)
	e.write(filepath.Join(e.home, ".codex", "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}]}}`)
	e.write(filepath.Join(e.home, ".cursor", "hooks.json"), `{"version":1,"hooks":{"stop":[{"command":"mine"}]}}`)
	qwenSettings := filepath.Join(e.home, ".qwen", "settings.json")
	kimiConfig := filepath.Join(e.home, ".kimi-code", "config.toml")
	kimiOwn := "# my settings\ndefault_model = \"kimi-k2\"\n"
	e.write(kimiConfig, kimiOwn)
	e.write(qwenSettings, `{"model":{"name":"qwen3-coder"},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}]}}`)
	e.write(filepath.Join(e.globalClaude, "my-own", "SKILL.md"), "# mine\n")
	e.write(filepath.Join(e.claude, "project-own", "SKILL.md"), "# mine too\n")
	e.remote()
	e.installEverything()
	e.ok("uninstall", "--yes")

	e.installed(e.globalClaude, "my-own")
	e.installed(e.claude, "project-own")
	if got := e.read(settings); !strings.Contains(got, "keep me") || !strings.Contains(got, `"model": "opus"`) || strings.Contains(got, "skl") {
		t.Errorf("settings.json should keep only the user's content:\n%s", got)
	}
	if got := e.read(notes); got != "# My rules\n\nBe brief.\n" {
		t.Errorf("CLAUDE.md should be the user's own text:\n%q", got)
	}
	e.write(filepath.Join(e.home, ".factory", "hooks.json"), `{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}]}`)
	for _, agent := range []string{".codex", ".cursor", ".factory"} {
		if got := e.read(filepath.Join(e.home, agent, "hooks.json")); !strings.Contains(got, "mine") || strings.Contains(got, "skl") {
			t.Errorf("%s should keep only the user's hook:\n%s", agent, got)
		}
		e.installed(filepath.Join(e.home, agent), "hooks.json")
	}
	if got := e.read(qwenSettings); !strings.Contains(got, "mine") || !strings.Contains(got, "qwen3-coder") || strings.Contains(got, "skl") {
		t.Errorf("Qwen Code's settings.json should keep only the user's content:\n%s", got)
	}
	if got := e.read(kimiConfig); got != kimiOwn {
		t.Errorf("Kimi Code's config.toml should be the user's own text:\n%q", got)
	}
	if _, err := os.Stat(settings + ".skl-backup"); err == nil {
		t.Error("the backup should be gone")
	}
}

func TestUninstallAsksFirst(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.installEverything()
	before := e.files()

	out := e.ok("uninstall", "--dry-run")
	for _, want := range []string{"would be removed", "k8s-debug", "go-review", "hooks.json", ".skilllab", "kept", ".skilllab.json"} {
		if !strings.Contains(out, want) {
			t.Errorf("the dry run should mention %q:\n%s", want, out)
		}
	}
	var preview struct {
		OK     bool
		DryRun bool `json:"dry_run"`
		Files  []fileChange
	}
	if err := json.Unmarshal([]byte(e.ok("uninstall", "--dry-run", "--json")), &preview); err != nil || !preview.OK || !preview.DryRun || len(preview.Files) == 0 {
		t.Errorf("uninstall --dry-run --json: %+v, %v", preview, err)
	}
	e.fails("needs a yes", "uninstall")
	e.fails("needs a yes", "uninstall", "--json")
	pretend(t, "n\n")
	if out := e.ok("uninstall"); !strings.Contains(out, "will be removed") || !strings.Contains(out, "Nothing removed") {
		t.Errorf("saying no should keep everything:\n%s", out)
	}
	e.sameFiles(before)

	pretend(t, "y\n")
	e.ok("uninstall")
	if _, err := os.Stat(filepath.Join(e.home, ".skilllab")); err == nil {
		t.Error("saying yes should remove ~/.skilllab")
	}
}

func TestUninstallProtectsUnpublishedWork(t *testing.T) {
	tests := map[string]struct {
		change func(e *env, clone string)
		want   string
	}{
		"edited skill":  {func(e *env, clone string) { e.skill(clone, "go-review", "Better.") }, "skills/go-review/SKILL.md"},
		"new skill":     {func(e *env, clone string) { e.skill(clone, "brand-new", "New.") }, "skills/brand-new/SKILL.md"},
		"deleted skill": {func(e *env, clone string) { os.RemoveAll(filepath.Join(clone, "skills", "k8s-debug")) }, "skills/k8s-debug/SKILL.md"},
		"other file":    {func(e *env, clone string) { e.write(filepath.Join(clone, "README.md"), "mine") }, "README.md"},
		"unpushed commit": {func(e *env, clone string) {
			e.skill(clone, "committed", "Committed.")
			e.commit(clone)
		}, "commit "},
		"other branch": {func(e *env, clone string) {
			e.git(clone, "switch", "--quiet", "-c", "idea")
			e.skill(clone, "idea", "Idea.")
			e.commit(clone)
			e.git(clone, "switch", "--quiet", "-")
		}, "commit "},
		"stash": {func(e *env, clone string) {
			e.skill(clone, "go-review", "Stashed.")
			e.git(clone, "stash", "--quiet")
		}, "stash@{0}"},
		"detached commit": {func(e *env, clone string) {
			e.git(clone, "switch", "--quiet", "--detach")
			e.skill(clone, "loose", "Loose.")
			e.commit(clone)
		}, "commit "},
		"tagged commit": {func(e *env, clone string) {
			e.git(clone, "switch", "--quiet", "--detach")
			e.skill(clone, "tagged", "Tagged.")
			e.commit(clone)
			e.git(clone, "tag", "keep")
			e.git(clone, "switch", "--quiet", "-")
		}, "commit "},
		"ignored file": {func(e *env, clone string) {
			e.write(filepath.Join(clone, ".git", "info", "exclude"), "private.txt")
			e.write(filepath.Join(clone, "skills", "go-review", "private.txt"), "mine")
		}, "skills/go-review/private.txt"},
		"worktree": {func(e *env, clone string) {
			e.git(clone, "worktree", "add", "--quiet", "-b", "side", filepath.Join(e.home, "side"))
		}, "side"},
		"clone without git": {func(e *env, clone string) {
			os.RemoveAll(filepath.Join(clone, ".git"))
		}, "skills/go-review/SKILL.md"},
		"own file": {func(e *env, _ string) {
			e.write(filepath.Join(e.home, ".skilllab", "notes.txt"), "mine")
		}, ".skilllab/notes.txt"},
		"edited copy": {func(e *env, _ string) { e.write(filepath.Join(e.claude, "go-review", "SKILL.md"), "edited") }, "edited after it was installed"},
		"broken clone": {func(e *env, clone string) {
			os.RemoveAll(filepath.Join(clone, ".git"))
			e.write(filepath.Join(clone, ".git"), "broken")
		}, "couldn't check"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			_, clone := e.remote()
			e.installEverything()
			test.change(e, clone)
			before := e.files()

			e.fails(test.want, "uninstall", "--yes")
			e.fails("nothing was removed", "uninstall", "--yes", "--json")
			if out := e.ok("uninstall", "--dry-run"); !strings.Contains(out, "will stop") || !strings.Contains(out, test.want) || !strings.Contains(out, "would be removed") {
				t.Errorf("the dry run should show what stops it and the full list:\n%s", out)
			}
			e.sameFiles(before)
			if out := e.ok("uninstall", "--force", "--dry-run"); !strings.Contains(out, "will be lost") || !strings.Contains(out, test.want) {
				t.Errorf("--force should list what is lost:\n%s", out)
			}
			e.ok("uninstall", "--yes", "--force")
			if _, err := os.Stat(filepath.Join(e.home, ".skilllab")); err == nil {
				t.Error("--force should remove ~/.skilllab")
			}
			e.installed(e.claude)
		})
	}
}

func TestUninstallIgnoresTheGeneratedIndex(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	e.write(filepath.Join(clone, "index.json"), "{}")
	e.write(filepath.Join(clone, "skills", ".DS_Store"), "x")
	e.ok("uninstall", "--yes")
}

func TestUninstallCoversEveryKnownProject(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("add", "go-review")
	second, moved := filepath.Join(e.home, "code", "second"), filepath.Join(e.home, "code", "moved")
	for _, dir := range []string{second, moved} {
		e.git(dir, "init", "--quiet")
		t.Chdir(dir)
		e.ok("add", "k8s-debug")
	}
	t.Chdir(e.home)
	if err := os.Rename(moved, moved+"-away"); err != nil {
		t.Fatal(err)
	}
	e.write(filepath.Join(second, ".skilllab.json"), "{ broken")

	out := e.ok("uninstall", "--yes")
	if !strings.Contains(out, "not found") || !strings.Contains(out, "code/moved") {
		t.Errorf("uninstall should name the project it can't find:\n%s", out)
	}
	e.installed(e.claude)
	e.installed(filepath.Join(second, ".claude", "skills"))
	e.installed(filepath.Join(moved+"-away", ".claude", "skills"), "k8s-debug")
}

func TestUninstallCoversBothAccounts(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup", "--hook", "--claude-md", "--codex-hook", "--yes")
	e.ok("push")
	claude, codex := filepath.Join(e.home, "claude-work"), filepath.Join(e.home, "codex-work")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	e.ok("setup", "--hook", "--claude-md", "--codex-hook", "--yes")
	e.ok("uninstall", "--yes")
	for _, dir := range []string{claude, codex, filepath.Join(e.home, ".claude"), filepath.Join(e.home, ".codex")} {
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s should be gone, because only skl used it", dir)
		}
	}
}

func TestUninstallWithoutALibrary(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.home, ".claude", "settings.json"), "{ not json, no hook")
	before := e.files()
	if out := e.ok("uninstall", "--yes"); !strings.Contains(out, "Found nothing to remove") {
		t.Errorf("there is nothing to remove:\n%s", out)
	}
	e.sameFiles(before)
	e.write(filepath.Join(e.home, ".claude", "settings.json"), "{ skl hook session")
	e.fails("settings.json is not plain JSON", "uninstall", "--yes")
}

func TestUninstallWithAnEmptyLibrary(t *testing.T) {
	e := newEnv(t)
	empty := filepath.Join(filepath.Dir(e.repo), "empty.git")
	e.git(empty, "init", "--quiet", "--bare")
	e.ok("init", "--repo", empty)
	e.ok("uninstall", "--yes")
}

func TestUninstallFollowsLinksSafely(t *testing.T) {
	e := newEnv(t)
	e.remote()
	dotfiles := filepath.Join(e.home, "dotfiles", "CLAUDE.md")
	e.write(dotfiles, "")
	notes := filepath.Join(e.home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(notes), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, notes); err != nil {
		t.Fatal(err)
	}
	e.ok("setup", "--claude-md", "--yes")
	e.ok("push")
	e.ok("uninstall", "--yes")
	if info, err := os.Lstat(notes); err != nil || info.Mode()&os.ModeSymlink == 0 || e.read(dotfiles) != "" {
		t.Errorf("the user's link and file should stay: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(dotfiles)); !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == "CLAUDE.md" }) {
		t.Error("the linked file is gone")
	}
}

func TestUninstallKeepsLinkedFolders(t *testing.T) {
	for _, linked := range []string{".claude", filepath.Join(".claude", "skills"), ".agents", filepath.Join(".agents", "skills"), ".codex"} {
		t.Run(linked, func(t *testing.T) {
			e := newEnv(t)
			e.remote()
			link, real := filepath.Join(e.home, linked), filepath.Join(e.home, "dotfiles", filepath.Base(linked))
			for _, dir := range []string{filepath.Dir(link), real} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(real, link); err != nil {
				t.Fatal(err)
			}
			e.ok("setup", "--hook", "--claude-md", "--codex-hook", "--yes")
			e.ok("push")
			e.ok("uninstall", "--yes")
			if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the user's link is gone: %v", err)
			}
			if _, err := os.Stat(link); err != nil {
				t.Errorf("the linked folder is gone: %v", err)
			}
			e.installed(real)
		})
	}
}

func TestUninstallWorksWithABrokenConfig(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("setup", "--hook", "--yes")
	e.ok("push")
	e.write(filepath.Join(e.home, ".skilllab", "config.json"), "{ broken")
	e.ok("uninstall", "--yes")
	e.installed(e.globalClaude)
	if _, err := os.Stat(filepath.Join(e.home, ".skilllab")); err == nil {
		t.Error("~/.skilllab should be gone")
	}
}

func TestUninstallCanFinishAfterAFailure(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to read-only folders")
	}
	e := newEnv(t)
	e.remote()
	e.ok("add", "go-review")
	if err := os.Chmod(e.claude, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(e.claude, 0o755) })
	e.fails("stopped before everything was removed", "uninstall", "--yes")
	if err := os.Chmod(e.claude, 0o755); err != nil {
		t.Fatal(err)
	}
	e.ok("uninstall", "--yes")
	if _, err := os.Stat(e.claude); err == nil {
		t.Error("the second run should finish the work")
	}
}

func TestUninstallCanFinishAfterAFailureInTheLibrary(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to read-only folders")
	}
	e := newEnv(t)
	_, clone := e.remote()
	locked := filepath.Join(clone, "skills", "go-review")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	e.fails("add --force to finish", "uninstall", "--yes")
	if err := os.Chmod(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	e.ok("uninstall", "--yes", "--force")
	if _, err := os.Stat(filepath.Join(e.home, ".skilllab")); err == nil {
		t.Error("~/.skilllab should be gone")
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(buffer []byte) (int, error) { return read(buffer) }

func TestUninstallStopsWhenWorkAppearsDuringTheQuestion(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	e.ok("add", "go-review")
	pretend(t, "")
	stdin = readerFunc(func(buffer []byte) (int, error) {
		e.skill(clone, "late", "Late.")
		return copy(buffer, "y\n"), nil
	})
	e.fails("changed while", "uninstall")
	e.installed(e.claude, "go-review")
	e.installed(filepath.Join(clone, "skills"), "go-review", "k8s-debug", "late")
}

func TestUninstallKeepsANoteThatLooksLikeEmptyJSON(t *testing.T) {
	e := newEnv(t)
	e.remote()
	notes := filepath.Join(e.home, ".claude", "CLAUDE.md")
	e.ok("setup", "--claude-md", "--yes")
	e.ok("push")
	e.write(notes, e.read(notes)+"{}\n")
	e.ok("uninstall", "--yes")
	if got := e.read(notes); !strings.Contains(got, "{}") {
		t.Errorf("the user's text is gone: %q", got)
	}
}

func TestUninstallContinuesOnceAnEditedCopyIsPublished(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("add", "go-review")
	copied := filepath.Join(e.claude, "go-review")
	e.write(filepath.Join(copied, "SKILL.md"), strings.Replace(e.read(filepath.Join(copied, "SKILL.md")), "---\n", "---\nlicense: MIT\n", 1))
	e.fails("then skl sync", "uninstall", "--yes")
	e.ok("import", copied, "--force")
	e.ok("push")
	e.ok("sync")
	e.ok("uninstall", "--yes")
	e.installed(e.claude)
}

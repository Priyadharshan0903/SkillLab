package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// env is a throwaway machine: its own home folder, a skills repo and a project.
type env struct {
	t                   *testing.T
	home, repo, project string
	claude, codex       string // the project's skills folders
	globalClaude        string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, home: filepath.Join(root, "home"), repo: filepath.Join(root, "my-skills")}
	e.project = filepath.Join(e.home, "code", "app")
	e.claude = filepath.Join(e.project, ".claude", "skills")
	e.codex = filepath.Join(e.project, ".agents", "skills")
	e.globalClaude = filepath.Join(e.home, ".claude", "skills")
	t.Setenv("HOME", e.home)
	t.Setenv("CLAUDE_CONFIG_DIR", "") // a developer's own setting must not leak in
	// Tests never have a terminal, wherever they run, unless one says otherwise.
	oldTerm := isTerminal
	isTerminal = func() bool { return false }
	t.Cleanup(func() { isTerminal = oldTerm })
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.com")
	}
	e.git(e.repo, "init", "--quiet")
	e.git(e.project, "init", "--quiet")
	e.skill(e.repo, "go-review", "Review Go changes.")
	e.write(filepath.Join(e.repo, "skills", "go-review", "scripts", "lint.sh"), "#!/bin/sh\n")
	e.skill(e.repo, "k8s-debug", "Debug pods.")
	e.commit(e.repo)
	t.Chdir(e.project)
	return e
}

func (e *env) git(dir string, args ...string) string {
	e.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (e *env) commit(repo string) {
	e.t.Helper()
	e.git(repo, "add", "-A")
	e.git(repo, "commit", "--quiet", "-m", "x")
}

func (e *env) skill(repo, name, description string) {
	e.t.Helper()
	e.write(filepath.Join(repo, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+description+"\n---\n")
}

func (e *env) write(path, content string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(path string) string {
	e.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

// run executes skl and returns everything it printed and its exit code.
func (e *env) run(args ...string) (string, int) {
	var out bytes.Buffer
	code := Run(args, &out, &out)
	return out.String(), code
}

func (e *env) ok(args ...string) string {
	e.t.Helper()
	out, code := e.run(args...)
	if code != 0 {
		e.t.Fatalf("skl %v failed:\n%s", args, out)
	}
	return out
}

func (e *env) fails(want string, args ...string) {
	e.t.Helper()
	out, code := e.run(args...)
	if code == 0 || !strings.Contains(out, want) {
		e.t.Errorf("skl %v: exit %d, output %q; want a failure mentioning %q", args, code, out, want)
	}
}

func (e *env) installed(dir string, want ...string) {
	e.t.Helper()
	entries, _ := os.ReadDir(dir)
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		e.t.Errorf("%s has %v, want %v", dir, got, want)
	}
}

func TestAddSyncRemove(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	if out := e.ok("add", "go-review"); !strings.Contains(out, "not run: scripts/lint.sh") {
		t.Errorf("add should list scripts, got %q", out)
	}
	e.installed(e.claude, "go-review")
	e.installed(e.codex, "go-review")
	if got := e.git(e.project, "status", "--porcelain", "-uall"); got != "?? .skilllab.json\n" {
		t.Errorf("only .skilllab.json should show up in git, got %q", got)
	}

	// A second checkout gets the same skills from the file alone, from a subfolder.
	other := filepath.Join(e.home, "code", "app2")
	e.write(filepath.Join(other, ".skilllab.json"), e.read(filepath.Join(e.project, ".skilllab.json")))
	e.git(other, "init", "--quiet")
	sub := filepath.Join(other, "pkg")
	os.Mkdir(sub, 0o755)
	t.Chdir(sub)
	e.ok("sync")
	e.installed(filepath.Join(other, ".claude", "skills"), "go-review")

	t.Chdir(e.project)
	if out := e.ok("sync"); !strings.Contains(out, "up to date") {
		t.Errorf("second sync: %q", out)
	}
	e.ok("remove", "go-review")
	e.installed(e.claude)
	e.installed(e.codex)
	e.fails("not listed", "remove", "go-review")
}

func TestHandMadeSkillsAreNeverTouched(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	mine := filepath.Join(e.claude, "go-review", "SKILL.md")
	e.write(mine, "my own")
	e.write(filepath.Join(e.claude, "notes", "SKILL.md"), "also mine")

	// The name is taken in one folder, so add changes nothing anywhere.
	e.fails("skl didn't install it", "add", "go-review", "--force")
	e.installed(e.codex)
	if _, err := os.Stat(filepath.Join(e.project, ".skilllab.json")); err == nil {
		t.Error("a failed add must not create .skilllab.json")
	}

	// sync installs what it can and reports the rest.
	e.write(filepath.Join(e.project, ".skilllab.json"), `{"sources":["`+e.repo+`"],"agents":["claude-code"],"skills":["go-review","k8s-debug"]}`)
	e.fails("Left alone: 1", "sync", "--force")
	e.installed(e.claude, "go-review", "k8s-debug", "notes")
	e.ok("remove", "go-review")
	if e.read(mine) != "my own" {
		t.Error("a hand-made skill was changed")
	}
	e.installed(e.claude, "go-review", "k8s-debug", "notes")
}

func TestEditedCopiesNeedForce(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	copied := filepath.Join(e.claude, "go-review", "SKILL.md")
	e.write(copied, "edited")

	e.fails("edited since", "sync")
	e.fails("edited since", "remove", "go-review")
	if e.read(copied) != "edited" {
		t.Fatal("the edit was lost")
	}
	e.installed(e.codex, "go-review") // remove must be all or nothing
	e.ok("sync", "--force")
	if !strings.Contains(e.read(copied), "Review Go changes.") {
		t.Error("--force should restore the skill")
	}
}

func TestUpdatePullsAndSyncs(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	e.ok("add", "--global", "k8s-debug")
	e.installed(e.globalClaude, "k8s-debug")
	e.installed(e.claude, "go-review")

	e.skill(e.repo, "go-review", "Review Go better.")
	e.skill(e.repo, "k8s-debug", "Debug pods better.")
	e.commit(e.repo)
	e.ok("update")
	for _, path := range []string{filepath.Join(e.claude, "go-review"), filepath.Join(e.globalClaude, "k8s-debug")} {
		if !strings.Contains(e.read(filepath.Join(path, "SKILL.md")), "better") {
			t.Errorf("%s was not updated", path)
		}
	}

	if err := os.Rename(e.repo, e.repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	e.fails("no installed skills were changed", "update")
	e.ok("sync") // works offline
}

func TestDroppingAnAgentCleansUp(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	file := filepath.Join(e.project, ".skilllab.json")
	var p map[string]any
	if err := json.Unmarshal([]byte(e.read(file)), &p); err != nil {
		t.Fatal(err)
	}
	p["agents"] = []string{"claude-code"}
	data, _ := json.Marshal(p)
	e.write(file, string(data))
	e.ok("sync")
	e.installed(e.claude, "go-review")
	e.installed(e.codex)
}

func TestAgentFoldersLinkedTogether(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	if err := firstError(os.MkdirAll(e.codex, 0o755), os.MkdirAll(filepath.Dir(e.claude), 0o755), os.Symlink(e.codex, e.claude)); err != nil {
		t.Fatal(err)
	}
	e.write(filepath.Join(e.project, ".skilllab.json"), `{"sources":["`+e.repo+`"],"agents":["claude-code"],"skills":["go-review"]}`)
	e.ok("sync")
	e.ok("sync")
	e.installed(e.claude, "go-review")
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestSameNameInTwoSources(t *testing.T) {
	e := newEnv(t)
	second := filepath.Join(filepath.Dir(e.repo), "team-skills")
	e.git(second, "init", "--quiet")
	e.skill(second, "go-review", "The team's version.")
	e.skill(second, "team-only", "Only here.")
	e.commit(second)
	e.ok("init", "--repo", e.repo)
	e.ok("init", "--repo", second)

	e.fails("choose one with --source", "add", "go-review")
	e.ok("add", "go-review", "--source", second)
	if !strings.Contains(e.read(filepath.Join(e.claude, "go-review", "SKILL.md")), "team's") {
		t.Error("--source was ignored")
	}
	e.ok("add", "team-only")
	// Bringing in the first repo would make go-review ambiguous.
	e.fails("have a skill named", "add", "k8s-debug")
	e.installed(e.claude, "go-review", "team-only")
}

func TestUntrustedProjectFile(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.project, ".skilllab.json")
	e.write(file, `{"sources":["github.com/stranger/skills"],"agents":["codex"],"skills":["x"]}`)
	e.fails("if you trust it", "sync")
	e.ok("init", "--repo", e.repo)
	e.write(file, `{"sources":["`+e.repo+`"],"agents":["codex"],"skills":["../../../secrets"]}`)
	e.fails("invalid skill name", "sync")
	e.write(file, `{"sources":[],"agents":["codex"],"skils":["x"]}`)
	e.fails("skils", "sync")
}

func TestNewAndIndex(t *testing.T) {
	e := newEnv(t)
	e.fails("no skills repo is set up", "list")
	e.ok("init", "--repo", e.repo)
	e.ok("init", "--repo", e.repo) // running it again is harmless
	if out := e.ok("list"); !strings.Contains(out, "go-review") {
		t.Errorf("list should work before index.json exists, got %q", out)
	}
	var made struct{ Path string }
	if err := json.Unmarshal([]byte(e.ok("new", "my-skill", "--json")), &made); err != nil {
		t.Fatal(err)
	}
	e.fails("already exists", "new", "my-skill")
	e.fails("description is empty", "index")
	e.write(made.Path, strings.Replace(e.read(made.Path), `""`, `"Unicorn care."`, 1))
	e.ok("index")
	if out := e.ok("search", "unicorn"); !strings.Contains(out, "my-skill") || strings.Contains(out, "go-review") {
		t.Errorf("search = %q", out)
	}
}

func TestJSONOutput(t *testing.T) {
	e := newEnv(t)
	for _, args := range [][]string{
		{"list"}, {"bogus"}, {"init"}, {"init", "--nope"}, // failures
		{"init", "--repo", e.repo}, {"list"}, {"search", "nothing-like-this"}, {"add", "go-review"},
		{"sync"}, {"update"}, {"remove", "go-review"}, {"index"}, {"import", filepath.Join(e.repo, "skills", "k8s-debug")}, {"new", "x"}, {"push"},
	} {
		out, code := e.run(append(args, "--json")...)
		var v map[string]any
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Errorf("skl %v printed invalid JSON: %v\n%s", args, err, out)
		}
		if _, failed := v["error"]; failed != (code != 0) {
			t.Errorf("skl %v: exit %d but output %s", args, code, out)
		}
	}
}

func TestEmptySkillsRepo(t *testing.T) {
	e := newEnv(t)
	empty := filepath.Join(filepath.Dir(e.repo), "empty.git")
	e.git(empty, "init", "--quiet", "--bare", "--initial-branch=main")
	e.ok("init", "--repo", empty)
	if out := e.ok("list"); !strings.Contains(out, "No skills yet") {
		t.Errorf("list = %q", out)
	}
	e.ok("update")
	e.fails("skill not found", "add", "go-review")

	// The first push arrives with an ordinary update.
	e.git(e.repo, "push", "--quiet", empty, "HEAD:refs/heads/main")
	e.ok("update")
	e.ok("add", "go-review")
	e.installed(e.claude, "go-review")

	if err := os.Rename(empty, empty+"-gone"); err != nil {
		t.Fatal(err)
	}
	e.fails("git pull failed", "update")
}

// remote makes a bare copy of the skills repo to push to, and sets it up.
func (e *env) remote() (bare, clone string) {
	e.t.Helper()
	bare = filepath.Join(filepath.Dir(e.repo), "remote.git")
	e.git(filepath.Dir(bare), "clone", "--quiet", "--bare", e.repo, bare)
	var out struct{ Path string }
	if err := json.Unmarshal([]byte(e.ok("init", "--repo", bare, "--json")), &out); err != nil {
		e.t.Fatal(err)
	}
	return bare, out.Path
}

func TestImportAndPush(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	// The folder name differs from the skill's name, which is what counts.
	mine := filepath.Join(e.home, "old", "Some Folder")
	e.write(filepath.Join(mine, "SKILL.md"), "---\nname: mine\ndescription: My skill.\n---\n")
	e.write(filepath.Join(mine, "scripts", "run.sh"), "echo hi\n")
	e.write(filepath.Join(mine, ".gitignore"), "*\n") // must not hide the skill from git

	if out := e.ok("import", mine); !strings.Contains(out, "added") || !strings.Contains(out, "scripts/run.sh") {
		t.Errorf("import = %q", out)
	}
	e.write(filepath.Join(clone, "skills", "mine", ".DS_Store"), "junk")
	e.write(filepath.Join(clone, "private-notes.txt"), "not a skill")
	if out := e.ok("push"); !strings.Contains(out, "Pushed: mine") {
		t.Errorf("push = %q", out)
	}
	files := e.git(bare, "ls-tree", "-r", "--name-only", "HEAD")
	for path, want := range map[string]bool{"skills/mine/SKILL.md": true, "skills/mine/scripts/run.sh": true, "index.json": true, ".DS_Store": false, "private-notes.txt": false, ".skilllab-tmp": false} {
		if strings.Contains(files, path) != want {
			t.Errorf("%s in the remote should be %v:\n%s", path, want, files)
		}
	}
	if got := strings.TrimSpace(e.git(bare, "log", "-1", "--format=%s")); got != "Update skills: mine" {
		t.Errorf("commit message = %q", got)
	}
	if out := e.ok("push"); !strings.Contains(out, "Nothing to push") {
		t.Errorf("second push = %q", out)
	}
	e.ok("add", "mine")
}

func TestImportRefuses(t *testing.T) {
	e := newEnv(t)
	_, clone := e.remote()
	dir := filepath.Join(e.home, "go-review")
	e.fails("not a skill folder", "import", e.project)
	e.fails("nope doesn't exist", "import", "nope")
	e.write(filepath.Join(dir, "SKILL.md"), "---\nname: go-review\ndescription: Different.\n---\n")
	library := filepath.Join(clone, "skills", "go-review", "SKILL.md")
	e.fails("use --force", "import", dir)
	if strings.Contains(e.read(library), "Different") {
		t.Error("the library's copy was replaced without --force")
	}
	e.fails("two of these folders", "import", "--force", dir, dir)
	e.ok("import", "--force", dir)
	if !strings.Contains(e.read(library), "Different") {
		t.Error("--force should replace the library's copy")
	}
	if out := e.ok("import", dir); !strings.Contains(out, "unchanged") {
		t.Errorf("importing again = %q", out)
	}
}

func TestEditsGoBackToTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.remote()
	e.ok("add", "go-review")
	copied := filepath.Join(e.claude, "go-review")
	e.write(filepath.Join(copied, "SKILL.md"), "---\nname: go-review\ndescription: Improved here.\n---\n")
	e.fails("skl import --force", "sync")
	e.ok("import", "--force", copied)
	e.ok("sync")
	e.ok("push")
	if got := e.read(filepath.Join(e.codex, "go-review", "SKILL.md")); !strings.Contains(got, "Improved here") {
		t.Errorf("the other agent's copy = %q", got)
	}
}

func TestPushStopsOnBrokenSkill(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	before := e.git(bare, "rev-parse", "HEAD")
	e.ok("new", "unfinished")
	e.fails("description is empty", "push")
	if e.git(bare, "rev-parse", "HEAD") != before || e.git(clone, "rev-parse", "HEAD") != before {
		t.Error("a broken skill must not be committed or pushed")
	}
}

func TestPushFromTwoMachines(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	other := filepath.Join(filepath.Dir(e.repo), "other-mac")
	e.git(filepath.Dir(other), "clone", "--quiet", bare, other)
	e.skill(clone, "from-a", "A.")
	e.skill(other, "from-b", "B.")
	e.write(filepath.Join(other, "index.json"), `{"version":1,"skills":[]}`)
	e.commit(other)
	e.git(other, "push", "--quiet")

	// Both sides have their own index.json; the generated file must not block this.
	e.ok("index")
	e.ok("push", "-m", "Add from-a")
	var idx struct{ Skills []struct{ Name string } }
	if err := json.Unmarshal([]byte(e.git(bare, "show", "HEAD:index.json")), &idx); err != nil {
		t.Fatal(err)
	}
	if len(idx.Skills) != 4 {
		t.Errorf("the pushed index should list all 4 skills, got %v", idx.Skills)
	}

	// A commit that couldn't be pushed goes out next time.
	if err := os.Rename(bare, bare+"-gone"); err != nil {
		t.Fatal(err)
	}
	e.skill(clone, "later", "L.")
	e.fails("nothing was pushed", "push")
	if err := os.Rename(bare+"-gone", bare); err != nil {
		t.Fatal(err)
	}
	e.commit(clone)
	e.ok("push")
	if !strings.Contains(e.git(bare, "ls-tree", "-r", "--name-only", "HEAD"), "skills/later/SKILL.md") {
		t.Error("the waiting commit was not pushed")
	}
}

func TestFirstPushToEmptyRepo(t *testing.T) {
	e := newEnv(t)
	empty := filepath.Join(filepath.Dir(e.repo), "empty.git")
	e.git(empty, "init", "--quiet", "--bare", "--initial-branch=main")
	e.ok("init", "--repo", empty)
	e.fails("nothing was pushed", "push")
	e.ok("import", filepath.Join(e.repo, "skills", "go-review"))
	e.ok("push")
	e.ok("update")
	e.ok("add", "go-review")
}

func TestHomeIsNotAProject(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	t.Chdir(e.home)
	e.fails("use --global", "add", "go-review")
	e.ok("update")
}

func TestAgents(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.fails("no .skilllab.json here", "agents")
	e.ok("add", "go-review")
	file := filepath.Join(e.project, ".skilllab.json")

	// Cursor and Codex share a folder, so it stays until neither is used.
	e.ok("agents", "cursor", "claude-code", "cursor")
	e.installed(e.codex, "go-review")
	e.ok("agents", "claude-code")
	e.installed(e.codex)
	e.installed(e.claude, "go-review")
	e.ok("agents", "cursor")
	e.installed(e.codex, "go-review")
	e.installed(e.claude)
	var out struct {
		Agents []struct {
			Name    string
			Enabled bool
		}
	}
	if err := json.Unmarshal([]byte(e.ok("agents", "--json")), &out); err != nil {
		t.Fatal(err)
	}
	for _, g := range out.Agents {
		if g.Enabled != (g.Name == "cursor") {
			t.Errorf("%s enabled = %v", g.Name, g.Enabled)
		}
	}

	// Nothing changes if the name is wrong or an edited copy would be lost.
	before := e.read(file)
	e.fails("unknown agent", "agents", "curser")
	e.write(filepath.Join(e.codex, "go-review", "SKILL.md"), "edited")
	e.fails("edited since", "agents", "claude-code")
	e.installed(e.claude)
	if e.read(file) != before {
		t.Error("a failed change must not be saved")
	}

	// The global choice is also the default for new projects.
	e.ok("agents", "--global", "claude-code")
	other := filepath.Join(e.home, "code", "app2")
	e.git(other, "init", "--quiet")
	t.Chdir(other)
	e.ok("add", "go-review")
	e.installed(filepath.Join(other, ".claude", "skills"), "go-review")
	e.installed(filepath.Join(other, ".agents", "skills"))
}

func TestSecretsAreNotPublished(t *testing.T) {
	e := newEnv(t)
	bare, clone := e.remote()
	mine := filepath.Join(e.home, "mine")
	e.write(filepath.Join(mine, "SKILL.md"), "---\nname: mine\ndescription: My skill.\n---\n")
	e.write(filepath.Join(mine, ".env"), "TOKEN=hunter2\n")
	e.fails(".env: this kind of file", "import", mine)
	e.installed(filepath.Join(clone, "skills"), "go-review", "k8s-debug")

	// Copied into the library by hand, so import never saw it.
	before := e.git(bare, "rev-parse", "HEAD")
	e.write(filepath.Join(clone, "skills", "k8s-debug", ".env"), "TOKEN=hunter2\n")
	e.fails("k8s-debug/.env", "push")
	if out, _ := e.run("push"); strings.Contains(out, "hunter2") {
		t.Error("the secret itself was printed")
	}
	if e.git(bare, "rev-parse", "HEAD") != before || e.git(clone, "rev-parse", "HEAD") != before {
		t.Error("a secret must not be committed or pushed")
	}
	e.ok("push", "--allow-secrets")
	if !strings.Contains(e.git(bare, "ls-tree", "-r", "--name-only", "HEAD"), "k8s-debug/.env") {
		t.Error("--allow-secrets should push the file")
	}
}

func TestStatusReadOnly(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	e.ok("add", "-g", "k8s-debug")
	e.skill(e.repo, "go-review", "Published revision.")
	e.commit(e.repo)
	edited := filepath.Join(e.claude, "go-review", "SKILL.md")
	e.write(edited, "my edits")
	check := func(want ...string) {
		t.Helper()
		var report struct{ Skills []skillStatus }
		out := e.ok("status", "--json")
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range report.Skills {
			if row.LastChanged == "" {
				t.Fatal(out)
			}
			got = append(got, row.Status)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatal(out)
		}
	}
	check("up_to_date", "up_to_date", "edited", "out_of_date")
	if e.read(edited) != "my edits" {
		t.Fatal("overwrote edits")
	}
	if out := e.ok("list"); strings.Contains(out, "Published revision") {
		t.Fatal("changed local repo")
	}
	if err := os.RemoveAll(filepath.Join(e.codex, "go-review")); err != nil {
		t.Fatal(err)
	}
	check("up_to_date", "up_to_date", "edited", "missing")
	e.write(filepath.Join(e.codex, "go-review", "SKILL.md"), "mine")
	check("up_to_date", "up_to_date", "edited", "unmanaged")
	if err := os.RemoveAll(filepath.Join(e.repo, "skills", "k8s-debug")); err != nil {
		t.Fatal(err)
	}
	e.commit(e.repo)
	check("missing_remote", "missing_remote", "edited", "unmanaged")
}

func TestAllProjects(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	other := filepath.Join(e.home, "other")
	e.git(other, "init", "--quiet")
	t.Chdir(other)
	e.ok("add", "go-review")
	e.skill(e.repo, "go-review", "New revision.")
	e.commit(e.repo)
	e.ok("update")
	path := filepath.Join(e.claude, "go-review", "SKILL.md")
	if strings.Contains(e.read(path), "New revision") {
		t.Fatal("updated unrelated project")
	}
	if out := e.ok("status", "--all"); strings.Count(out, "out of date") != 2 || strings.Count(out, "up to date") != 2 {
		t.Fatal(out)
	}
	e.ok("update", "--all")
	if !strings.Contains(e.read(path), "New revision") {
		t.Fatal("skipped known project")
	}
	if err := os.RemoveAll(e.project); err != nil {
		t.Fatal(err)
	}
	e.ok("update", "--all")
	if _, err := os.Stat(e.project); !os.IsNotExist(err) {
		t.Fatal("recreated deleted project")
	}
}

func TestSearchBodyAndTypos(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.repo, "skills", "go-review", "SKILL.md")
	e.write(path, e.read(path)+"Inspect goroutines privately.\n")
	e.commit(e.repo)
	e.ok("init", "--repo", e.repo)
	for _, q := range []string{"goroutines", "goroutiens", "goroutnes", "goroutiness", "goroutinas", "golang"} {
		out := e.ok("search", q, "--json")
		if !strings.Contains(out, "go-review") || strings.Contains(out, "privately") {
			t.Errorf("%q: %s", q, out)
		}
	}
	if out := e.ok("search", "kubernetes"); !strings.Contains(out, "k8s-debug") {
		t.Fatal(out)
	}
}

func TestStatusUnpublished(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	local, err := filepath.Glob(filepath.Join(e.home, ".skilllab", "sources", "local", "*"))
	if err != nil || len(local) != 1 {
		t.Fatal(local, err)
	}
	e.skill(local[0], "go-review", "Unpublished draft.")
	e.ok("sync")
	if out := e.ok("status"); strings.Count(out, "unpublished") != 2 {
		t.Fatal(out)
	}
}

func TestStatusPendingRemovals(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")
	e.write(filepath.Join(e.claude, "go-review", "SKILL.md"), "my edits")
	e.write(filepath.Join(e.project, ".skilllab.json"), "{}")
	out := e.ok("status", "--all", "--json")
	if !strings.Contains(out, "pending_removal") || !strings.Contains(out, "edited") {
		t.Fatal(out)
	}
}

func TestUpdateRejectsSharedGlobalFolder(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "-g", "go-review")
	e.write(filepath.Join(e.project, ".skilllab.json"), "{}")
	if err := firstError(os.MkdirAll(filepath.Dir(e.claude), 0755), os.Symlink(e.globalClaude, e.claude)); err != nil {
		t.Fatal(err)
	}
	e.fails("shared skills folder", "update", "--all")
	e.installed(e.globalClaude, "go-review")
}

func TestUpdatePlansAllScopesBeforeInstalling(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "-g", "go-review")
	e.skill(e.repo, "go-review", "new revision")
	e.commit(e.repo)
	e.write(filepath.Join(e.project, ".skilllab.json"), `{"skills":["missing"]}`)
	e.fails("skill not found", "update", "--all")
	if strings.Contains(e.read(filepath.Join(e.globalClaude, "go-review", "SKILL.md")), "new revision") {
		t.Fatal("partial update")
	}
}

func TestAllRejectsExternalProjectSkills(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.write(filepath.Join(e.project, ".skilllab.json"), "{}")
	other := filepath.Join(e.home, "elsewhere")
	if err := firstError(os.MkdirAll(other, 0755), os.MkdirAll(filepath.Dir(e.codex), 0755), os.Symlink(other, e.codex)); err != nil {
		t.Fatal(err)
	}
	e.fails("outside the project", "update", "--all")
}

func TestNewerProjectFile(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	file := filepath.Join(e.project, ".skilllab.json")
	for _, content := range []string{
		`{"sources":["` + e.repo + `"],"agents":["claude-code"],"skills":[],"pins":{}}`,
		`{"sources":["` + e.repo + `"],"agents":["future-agent"],"skills":["go-review"]}`,
	} {
		e.write(file, content)
		e.fails("brew upgrade skl", "sync")
	}
}

func TestVersion(t *testing.T) {
	newEnv(t)
	old := releaseVersion
	t.Cleanup(func() { releaseVersion = old })
	releaseVersion = "1.2.3"
	var out bytes.Buffer
	if code := Run([]string{"--version"}, &out, &out); code != 0 || out.String() != "skl 1.2.3\n" {
		t.Errorf("exit %d, output %q", code, out.String())
	}
}

package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// doctorEnv puts one skl on the PATH and points the version check at a local
// repo, so the tests need no network.
func doctorEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	bin := filepath.Join(e.home, "bin")
	e.write(filepath.Join(bin, "skl"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(bin, "skl"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	releases := filepath.Join(filepath.Dir(e.repo), "releases.git")
	e.git(releases, "init", "--quiet", "--bare")
	old := releasesRepo
	releasesRepo = releases
	t.Cleanup(func() { releasesRepo = old })
	return e
}

type doctorReport struct {
	OK     bool
	Checks []doctorCheck
}

func (e *env) doctor(args ...string) (doctorReport, int) {
	e.t.Helper()
	out, code := e.run(append([]string{"doctor", "--json"}, args...)...)
	var report doctorReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		e.t.Fatalf("doctor printed invalid JSON: %v\n%s", err, out)
	}
	if report.OK != (code == 0) {
		e.t.Errorf("ok is %v but the exit code is %d", report.OK, code)
	}
	return report, code
}

func (r doctorReport) find(status, text string) *doctorCheck {
	for i, c := range r.Checks {
		if c.Status == status && strings.Contains(c.Name, text) {
			return &r.Checks[i]
		}
	}
	return nil
}

func (r doctorReport) String() string {
	var lines []string
	for _, c := range r.Checks {
		lines = append(lines, fmt.Sprintf("%s: %s (fix: %s)", c.Status, c.Name, c.Fix))
	}
	return strings.Join(lines, "\n")
}

func TestDoctorHealthyMachine(t *testing.T) {
	e := doctorEnv(t)
	e.remote()
	e.ok("push")
	e.ok("setup", "--hook", "--claude-md", "--codex-hook", "--cursor-hook", "--yes")
	e.ok("push")
	e.ok("add", "go-review")

	report, code := e.doctor()
	if code != 0 {
		t.Fatalf("a healthy machine should pass:\n%s", report)
	}
	for _, want := range []string{"git is installed", "one skl on your PATH", "config.json can be read", "skills, up to date", ".skilllab.json can be read", "match your library", "has the skilllab skill", "Codex session hook is installed"} {
		if report.find(checkOK, want) == nil {
			t.Errorf("missing ok check %q:\n%s", want, report)
		}
	}
	if out := e.ok("doctor"); !strings.Contains(out, "[ok] git is installed") {
		t.Errorf("text output = %q", out)
	}
}

func TestDoctorOptionalExtrasDontFail(t *testing.T) {
	e := doctorEnv(t)
	e.remote()
	e.ok("push")
	e.ok("setup", "--yes")
	e.ok("push")
	report, code := e.doctor()
	if code != 0 {
		t.Fatalf("missing hooks are optional:\n%s", report)
	}
	if c := report.find(checkOptional, "Cursor session hook"); c == nil || c.Fix != "skl setup --cursor-hook" {
		t.Errorf("the missing Cursor hook should be optional with a fix:\n%s", report)
	}
	if out := e.ok("doctor"); !strings.Contains(out, "[--] Cursor session hook") || !strings.Contains(out, "add it: skl setup --cursor-hook") {
		t.Errorf("text output = %q", out)
	}
}

func TestDoctorWithNoLibrary(t *testing.T) {
	e := doctorEnv(t)
	report, code := e.doctor()
	if code == 0 || report.find(checkProblem, "no library is set up") == nil {
		t.Fatalf("no library should be a problem:\n%s", report)
	}
	if c := report.find(checkProblem, "no library"); c.Fix != "skl init --repo <url>" {
		t.Errorf("fix = %q", c.Fix)
	}
}

func TestDoctorWithBrokenConfig(t *testing.T) {
	e := doctorEnv(t)
	e.write(filepath.Join(e.home, ".skilllab", "config.json"), "{ not json")
	e.fails("error", "list")
	report, code := e.doctor()
	if code == 0 || report.find(checkProblem, "config.json can't be read") == nil {
		t.Fatalf("a broken config should be a problem:\n%s", report)
	}
	if report.find(checkOK, "git is installed") == nil || report.find(checkProblem, "doesn't have the skilllab skill") == nil {
		t.Errorf("doctor should keep going after a broken config:\n%s", report)
	}
}

func TestDoctorWithoutNetwork(t *testing.T) {
	e := doctorEnv(t)
	bare, _ := e.remote()
	e.ok("push")
	releasesRepo = filepath.Join(e.home, "no-such-repo")
	if err := os.Rename(bare, bare+"-offline"); err != nil {
		t.Fatal(err)
	}
	report, _ := e.doctor()
	if c := report.find(checkProblem, "can't reach it"); c == nil || !strings.Contains(c.Fix, "network") {
		t.Errorf("an unreachable library should be a problem with a fix:\n%s", report)
	}
	if strings.Contains(report.String(), "newest version") || strings.Contains(report.String(), "is available") {
		t.Errorf("the version check should be skipped quietly:\n%s", report)
	}
	report, _ = e.doctor("--offline")
	if report.find(checkProblem, "can't reach") != nil || report.find(checkOK, "skills") == nil {
		t.Errorf("--offline should skip the network:\n%s", report)
	}
}

func TestDoctorFindsProblems(t *testing.T) {
	e := doctorEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	e.ok("add", "go-review")
	e.write(filepath.Join(e.claude, "go-review", "SKILL.md"), "---\nname: go-review\ndescription: Mine now.\n---\n")
	e.skill(clone, "k8s-debug", "Debug pods, not published yet.")
	other := filepath.Join(filepath.Dir(e.repo), "other")
	e.git(filepath.Dir(other), "clone", "--quiet", bare, other)
	e.skill(other, "pdf", "PDF files.")
	e.commit(other)
	e.git(other, "push", "--quiet")

	report, code := e.doctor()
	if code == 0 {
		t.Fatalf("problems should fail:\n%s", report)
	}
	for text, fix := range map[string]string{
		"changed here but not published: k8s-debug": "skl push",
		"the remote has changes":                    "skl update",
		"go-review was edited":                      "skl import",
	} {
		if c := report.find(checkProblem, text); c == nil || !strings.Contains(c.Fix, fix) {
			t.Errorf("want a problem %q with fix %q:\n%s", text, fix, report)
		}
	}
}

func TestDoctorFindsUnfinishedMerge(t *testing.T) {
	e := doctorEnv(t)
	_, clone := e.remote()
	e.ok("push")
	e.write(filepath.Join(clone, ".git", "MERGE_HEAD"), e.git(clone, "rev-parse", "HEAD")+"\n")
	report, _ := e.doctor("--offline")
	if c := report.find(checkProblem, "unfinished merge"); c == nil || !strings.Contains(c.Fix, "git merge --abort") {
		t.Errorf("want the unfinished merge reported:\n%s", report)
	}
}

func TestDoctorFindsTwoSklPrograms(t *testing.T) {
	e := doctorEnv(t)
	second := filepath.Join(e.home, "old-bin")
	e.write(filepath.Join(second, "skl"), "#!/bin/sh\necho old\n")
	if err := os.Chmod(filepath.Join(second, "skl"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+second)
	report, _ := e.doctor("--offline")
	if c := report.find(checkProblem, "2 different skl programs"); c == nil || !strings.Contains(c.Fix, filepath.Join(e.home, "bin", "skl")) {
		t.Errorf("want two skl programs reported:\n%s", report)
	}
}

func TestDoctorReportsANewerVersion(t *testing.T) {
	e := doctorEnv(t)
	e.remote()
	oldVersion := releaseVersion
	releaseVersion = "v0.4.0"
	t.Cleanup(func() { releaseVersion = oldVersion })
	work := filepath.Join(e.home, "release-work")
	e.git(work, "init", "--quiet")
	e.write(filepath.Join(work, "README"), "x")
	e.commit(work)
	for _, tag := range []string{"v0.3.9", "v0.4.0", "v0.10.1", "not-a-version"} {
		e.git(work, "tag", tag)
	}
	e.git(work, "push", "--quiet", "--tags", releasesRepo)
	report, _ := e.doctor()
	if c := report.find(checkOptional, "skl v0.10.1 is available"); c == nil || c.Fix != "brew upgrade skl" {
		t.Errorf("want the newer version:\n%s", report)
	}
}

// TestDoctorChangesNothing runs doctor on a machine with problems and checks
// that every file under the test folder is byte for byte the same.
func TestDoctorChangesNothing(t *testing.T) {
	e := doctorEnv(t)
	bare, clone := e.remote()
	e.ok("push")
	e.ok("setup", "--hook", "--yes")
	e.ok("add", "go-review")
	e.write(filepath.Join(e.claude, "go-review", "SKILL.md"), "---\nname: go-review\ndescription: Mine now.\n---\n")
	e.skill(clone, "k8s-debug", "Debug pods, not published yet.")
	other := filepath.Join(filepath.Dir(e.repo), "other")
	e.git(filepath.Dir(other), "clone", "--quiet", bare, other)
	e.skill(other, "pdf", "PDF files.")
	e.commit(other)
	e.git(other, "push", "--quiet")

	root := filepath.Dir(e.home)
	before := snapshot(t, root)
	e.doctor()
	e.run("doctor")
	if after := snapshot(t, root); after != before {
		t.Errorf("doctor changed files:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func snapshot(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v %d", path, info.Mode(), info.ModTime().UnixNano())
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(" %x", sha256.Sum256(data))
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestDoctorReportsTheBackgroundPull covers issue #41: with the skill menus on,
// doctor says whether the session hook's last background pull worked.
func TestDoctorReportsTheBackgroundPull(t *testing.T) {
	e := doctorEnv(t)
	bare, _ := e.remote()
	e.ok("push")
	report, _ := e.doctor("--offline")
	if strings.Contains(report.String(), "background pull") {
		t.Errorf("no background pull check while the menus are off:\n%s", report)
	}

	e.ok("setup", "--menus", "--yes")
	e.ok("push")
	report, _ = e.doctor("--offline")
	if report.find(checkOK, "background pull hasn't run yet") == nil {
		t.Errorf("before the first pull:\n%s", report)
	}

	e.ok("hook", "refresh")
	report, code := e.doctor("--offline")
	if code != 0 || report.find(checkOK, "background pull works: your library last synced") == nil {
		t.Errorf("after a good pull:\n%s", report)
	}

	// The remote goes away, as when a repo moves or the network is down.
	if err := os.Rename(bare, bare+"-gone"); err != nil {
		t.Fatal(err)
	}
	e.setPullState(pullState{Tried: time.Now().Add(-time.Hour), Synced: time.Now().Add(-2 * time.Hour)})
	if _, code := e.run("hook", "refresh"); code == 0 {
		t.Fatal("the pull should fail without its remote")
	}
	report, code = e.doctor("--offline")
	c := report.find(checkProblem, "background pull failed")
	if code == 0 || c == nil || !strings.Contains(c.Name, "it last synced") || !strings.Contains(c.Fix, "skl update") {
		t.Fatalf("after a failed pull:\n%s", report)
	}
	var state pullState
	if err := json.Unmarshal([]byte(e.read(filepath.Join(e.home, ".skilllab", pullStampFile))), &state); err != nil || state.Error == "" || !strings.Contains(c.Name, state.Error) {
		t.Errorf("the check should give the recorded error %q (%v): %s", state.Error, err, c.Name)
	}
	if out, _ := e.run("doctor", "--offline"); !strings.Contains(out, "[!!] the background pull failed") || !strings.Contains(out, "fix: skl update") {
		t.Errorf("text output = %q", out)
	}
}

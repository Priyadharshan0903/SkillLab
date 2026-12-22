package source

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// These read-only checks are for skl doctor. None of them changes the repo:
// they don't fetch, and ls-remote only asks the remote what it has.

// UnpublishedSkills lists the skills with uncommitted or untracked changes.
func (g Git) UnpublishedSkills(dir string) ([]string, error) {
	out, err := g.run(dir, "--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal", "--", "skills")
	if err != nil {
		return nil, err
	}
	var names []string
	for entry := range strings.SplitSeq(out, "\x00") {
		path := porcelainPath(entry)
		if parts := strings.Split(path, "/"); len(parts) > 2 && parts[0] == "skills" && !slices.Contains(names, parts[1]) {
			names = append(names, parts[1])
		}
	}
	return names, nil
}

// porcelainPath takes the path out of a git status --porcelain entry. run trims
// the output, so the first entry may have lost its leading space.
func porcelainPath(entry string) string {
	switch {
	case len(entry) > 3 && entry[2] == ' ':
		return entry[3:]
	case len(entry) > 2 && entry[1] == ' ':
		return entry[2:]
	}
	return ""
}

// UnfinishedMerge reports a merge, rebase or conflict left in the repo.
func (g Git) UnfinishedMerge(dir string) (string, error) {
	gitDir, err := g.run(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	for marker, what := range map[string]string{"MERGE_HEAD": "merge", "rebase-merge": "rebase", "rebase-apply": "rebase", "CHERRY_PICK_HEAD": "cherry-pick"} {
		if _, err := os.Stat(filepath.Join(gitDir, marker)); err == nil {
			return what, nil
		}
	}
	conflicts, err := g.run(dir, "--no-optional-locks", "diff", "--name-only", "--diff-filter=U")
	if conflicts != "" {
		return "conflict", err
	}
	return "", err
}

// CommitsAhead counts the commits here that the remote doesn't have yet, as
// far as this repo last heard from it.
func (g Git) CommitsAhead(dir string) (int, error) {
	count, err := g.run(dir, "rev-list", "--count", "@{upstream}..HEAD")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(count)
}

// RemoteHasNewCommits asks the remote for its branch and reports whether this
// repo has never seen that commit. It downloads nothing.
func (g Git) RemoteHasNewCommits(dir string, timeout time.Duration) (bool, error) {
	upstream, err := g.run(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return false, err
	}
	remote, branch, _ := strings.Cut(upstream, "/")
	out, err := g.runWithTimeout(dir, timeout, "ls-remote", "--heads", remote, "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	sha, _, _ := strings.Cut(out, "\t")
	if sha == "" {
		return false, nil
	}
	_, err = g.run(dir, "cat-file", "-e", sha+"^{commit}")
	return err != nil, nil
}

// LatestTag asks a remote for its tags and returns the highest vX.Y.Z.
func (g Git) LatestTag(url string, timeout time.Duration) (string, error) {
	out, err := g.runWithTimeout("", timeout, "ls-remote", "--tags", "--refs", "--", url)
	if err != nil {
		return "", err
	}
	latest := ""
	for line := range strings.SplitSeq(out, "\n") {
		_, ref, _ := strings.Cut(line, "\t")
		tag := strings.TrimPrefix(ref, "refs/tags/")
		if isRelease(tag) && (latest == "" || CompareVersions(tag, latest) > 0) {
			latest = tag
		}
	}
	if latest == "" {
		return "", errors.New("no release tags")
	}
	return latest, nil
}

func (g Git) runWithTimeout(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(slices.DeleteFunc(os.Environ(), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains(repoOverrideVariables, name)
	}), "GIT_TERMINAL_PROMPT=0")
	out, err := command.Output()
	if ctx.Err() != nil {
		return "", errors.New("timed out")
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return "", errors.New(strings.TrimSpace(firstLine(string(exitErr.Stderr))))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

func isRelease(tag string) bool {
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	if !strings.HasPrefix(tag, "v") || len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return false
		}
	}
	return true
}

// CompareVersions compares two vX.Y.Z versions like strings.Compare.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range 3 {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

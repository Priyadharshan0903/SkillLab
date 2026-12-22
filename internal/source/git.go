package source

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
)

var (
	publishedPaths = []string{"--", "skills", "index.json", ":(exclude,glob)**/.DS_Store", ":(exclude,glob)**/__pycache__/**"}

	repoOverrideVariables = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"}
)

type Git struct {
	NoPrompt bool
}

func (g Git) Clone(source config.Source, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_, err := g.run("", "clone", "--quiet", "--", source.URL, dir)
	return err
}

func (g Git) Pull(dir string) error {
	_, err := g.run(dir, "pull", "--quiet", "--ff-only")
	if err != nil && g.remoteIsEmpty(dir) {
		return nil
	}
	return err
}

func (g Git) remoteIsEmpty(dir string) bool {
	branches, err := g.run(dir, "ls-remote", "--quiet", "--heads", "origin")
	return err == nil && branches == ""
}

func (g Git) Commit(dir, message string) (changedSkills []string, err error) {
	if _, err := g.runOnPublishedPaths(dir, "add", "--all"); err != nil {
		return nil, err
	}
	stagedPaths, err := g.runOnPublishedPaths(dir, "diff", "--cached", "--relative", "--name-only", "--no-renames", "-z")
	if err != nil || stagedPaths == "" {
		return nil, err
	}
	for path := range strings.SplitSeq(stagedPaths, "\x00") {
		if parts := strings.Split(path, "/"); len(parts) > 2 && !slices.Contains(changedSkills, parts[1]) {
			changedSkills = append(changedSkills, parts[1])
		}
	}
	if message == "" {
		message = defaultCommitMessage(changedSkills)
	}
	_, err = g.runOnPublishedPaths(dir, "commit", "--quiet", "-m", message)
	return changedSkills, err
}

func defaultCommitMessage(changedSkills []string) string {
	if len(changedSkills) == 0 {
		return "Rebuild index.json"
	}
	return "Update skills: " + strings.Join(changedSkills, ", ")
}

func (g Git) Push(dir string) (pushed bool, err error) {
	if ahead, err := g.run(dir, "rev-list", "--count", "@{upstream}..HEAD"); err == nil && ahead == "0" {
		return false, nil
	}
	_, err = g.run(dir, "push", "--quiet", "--set-upstream", "origin", "HEAD")
	return err == nil, err
}

func (g Git) RestoreIndex(dir string) error {
	if _, err := g.run(dir, "cat-file", "-e", "HEAD:./index.json"); err != nil {
		if err := os.Remove(filepath.Join(dir, "index.json")); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	_, err := g.run(dir, "checkout", "--quiet", "HEAD", "--", "index.json")
	return err
}

func (g Git) LastChange(dir, skillName string) (string, error) {
	date, err := g.run(dir, "log", "-1", "--format=%cI", "HEAD", "--", "skills/"+skillName)
	if err != nil && g.hasNoCommits(dir) {
		return "", nil
	}
	return date, err
}

func (g Git) hasNoCommits(dir string) bool {
	refs, err := g.run(dir, "for-each-ref", "--count=1")
	return err == nil && refs == ""
}

func (g Git) HasUncommittedChanges(dir, skillName string) (bool, error) {
	changes, err := g.run(dir, "--no-optional-locks", "status", "--porcelain", "--", "skills/"+skillName)
	return changes != "", err
}

func (g Git) UnpublishedChanges(dir string) ([]string, error) {
	status, err := g.run(dir, "--no-optional-locks", "status", "--porcelain", "--untracked-files=all", "--ignored=matching", "--",
		".", ":(exclude)index.json", ":(exclude,glob)**/.DS_Store", ":(exclude,glob)**/__pycache__/**")
	if err != nil {
		return nil, err
	}
	var changes []string
	for line := range strings.Lines(status) {
		_, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		changes = append(changes, strings.TrimSpace(path))
	}
	commits, err := g.run(dir, "log", "--exclude=refs/stash", "--all", "--not", "--remotes", "--format=commit %h %s")
	if err != nil && !g.hasNoCommits(dir) {
		return nil, err
	}
	worktrees, err := g.run(dir, "worktree", "list")
	if err != nil {
		return nil, err
	}
	for _, worktree := range strings.Split(strings.TrimSpace(worktrees), "\n")[1:] {
		changes = append(changes, "worktree "+worktree)
	}
	stashes, err := g.run(dir, "stash", "list")
	for line := range strings.Lines(commits + "\n" + stashes) {
		if line = strings.TrimSpace(line); line != "" {
			changes = append(changes, line)
		}
	}
	return changes, err
}

func (g Git) runOnPublishedPaths(dir string, args ...string) (string, error) {
	return g.run(dir, append(args, publishedPaths...)...)
}

func (g Git) run(dir string, args ...string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Stdin = os.Stdin
	command.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains(repoOverrideVariables, name)
	})
	if g.NoPrompt {
		command.Stdin = nil
		command.Env = append(command.Env, "GIT_TERMINAL_PROMPT=0")
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("git is not installed")
	}
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w\n%s", args[0], err, strings.TrimSpace(stdout.String()+stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

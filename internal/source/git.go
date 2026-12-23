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

// HasUpstream reports whether the current branch tracks a remote branch.
func (g Git) HasUpstream(dir string) bool {
	_, err := g.run(dir, "rev-parse", "--verify", "--quiet", "@{upstream}")
	return err == nil
}

// Fetch downloads the remote's changes without touching the working tree.
func (g Git) Fetch(dir string) error {
	_, err := g.run(dir, "fetch", "--quiet")
	if err != nil && g.remoteIsEmpty(dir) {
		return nil
	}
	return err
}

// BehindUpstream reports whether the fetched upstream has commits that the
// current branch doesn't.
func (g Git) BehindUpstream(dir string) (bool, error) {
	count, err := g.run(dir, "rev-list", "--count", "HEAD..@{upstream}")
	return count != "0", err
}

// FastForward moves the current branch to its upstream, as git pull --ff-only
// would after a fetch.
func (g Git) FastForward(dir string) error {
	_, err := g.run(dir, "merge", "--quiet", "--ff-only", "@{upstream}")
	return err
}

// SkillsChangedUpstream lists the skills that the fetched upstream changed.
func (g Git) SkillsChangedUpstream(dir string) ([]string, error) {
	paths, err := g.run(dir, "diff", "--name-only", "--no-renames", "-z", "HEAD", "@{upstream}", "--", "skills")
	return skillNames(paths), err
}

// LocalChanges lists the skills with uncommitted or untracked changes, and
// says whether index.json differs from the last commit, in one git status.
func (g Git) LocalChanges(dir string) (skills []string, indexChanged bool, err error) {
	entries, err := g.runUntrimmed(dir, "--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal", "--", "skills", "index.json")
	if err != nil {
		return nil, false, err
	}
	var paths []string
	for entry := range strings.SplitSeq(entries, "\x00") {
		if len(entry) > 3 {
			paths = append(paths, entry[3:])
		}
	}
	return skillNames(strings.Join(paths, "\x00")), slices.Contains(paths, "index.json"), nil
}

func skillNames(nulSeparatedPaths string) []string {
	var names []string
	for path := range strings.SplitSeq(nulSeparatedPaths, "\x00") {
		if parts := strings.Split(path, "/"); len(parts) > 2 && parts[0] == "skills" && !slices.Contains(names, parts[1]) {
			names = append(names, parts[1])
		}
	}
	return names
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
	out, err := g.runUntrimmed(dir, args...)
	return strings.TrimSpace(out), err
}

// runUntrimmed keeps the output's leading spaces, which git status uses for
// an unchanged staging area.
func (g Git) runUntrimmed(dir string, args ...string) (string, error) {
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
	return stdout.String(), nil
}

// ChangedSkills lists the skills with uncommitted or untracked changes.
func (g Git) ChangedSkills(dir string) ([]string, error) {
	if g.hasNoCommits(dir) {
		return skillFolders(dir)
	}
	entries, err := g.run(dir, "--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal", "--", "skills")
	if err != nil {
		return nil, err
	}
	var names []string
	for entry := range strings.SplitSeq(entries, "\x00") {
		path := statusPath(entry)
		if parts := strings.Split(path, "/"); len(parts) > 2 && parts[0] == "skills" && !slices.Contains(names, parts[1]) {
			names = append(names, parts[1])
		}
	}
	return names, nil
}

// statusPath takes the path out of a git status --porcelain entry. run trims
// the output, so the first entry may have lost its leading space.
func statusPath(entry string) string {
	switch {
	case len(entry) > 3 && entry[2] == ' ':
		return entry[3:]
	case len(entry) > 2 && entry[1] == ' ':
		return entry[2:]
	}
	return ""
}

func skillFolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "skills"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// InHead reports whether the last commit has the skill.
func (g Git) InHead(dir, skillName string) bool {
	_, err := g.run(dir, "cat-file", "-e", "HEAD:skills/"+skillName)
	return err == nil
}

// AddWorktree checks the last commit out into an empty folder, with its own
// staging area, for building what is about to be published. Without commits
// it leaves the folder empty. Call RemoveWorktree when done.
func (g Git) AddWorktree(dir, into string) error {
	if g.hasNoCommits(dir) {
		return nil
	}
	_, err := g.run(dir, "worktree", "add", "--quiet", "--detach", into, "HEAD")
	return err
}

// RemoveWorktree removes a folder made by AddWorktree.
func (g Git) RemoveWorktree(dir, into string) error {
	if g.hasNoCommits(dir) {
		return os.RemoveAll(into)
	}
	_, err := g.run(dir, "worktree", "remove", "--force", into)
	return errors.Join(err, os.RemoveAll(into))
}

// CommitSkills commits the named skills and index.json, and nothing else.
func (g Git) CommitSkills(dir, message string, names []string) (changedSkills []string, err error) {
	paths := []string{"--", "index.json"}
	for _, name := range names {
		paths = append(paths, "skills/"+name)
	}
	paths = append(paths, publishedPaths[3:]...)
	if _, err := g.run(dir, append([]string{"add", "--all"}, paths...)...); err != nil {
		return nil, err
	}
	stagedPaths, err := g.run(dir, append([]string{"diff", "--cached", "--relative", "--name-only", "--no-renames", "-z"}, paths...)...)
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
	_, err = g.run(dir, append([]string{"commit", "--quiet", "-m", message}, paths...)...)
	return changedSkills, err
}

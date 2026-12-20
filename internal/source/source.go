// Package source manages local clones of skills repos through the user's own git,
// so skl never sees or stores credentials.
package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
)

var (
	scpRE     = regexp.MustCompile(`^(?:[A-Za-z0-9_][\w.-]*@)?([A-Za-z0-9][\w.-]*):([^/].*)$`)
	hostRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*(\.[A-Za-z0-9-]+)*$`)
	segmentRE = regexp.MustCompile(`^[A-Za-z0-9_][\w.-]*$`)
)

// Parse turns a repo URL, "github.com/owner/repo" or a local path into a source.
// The ID is the same however the repo is written, so projects can share it.
func Parse(raw string) (config.Source, error) {
	raw = strings.TrimSpace(raw)
	bad := func(why string) (config.Source, error) {
		return config.Source{}, fmt.Errorf("can't use this repo URL: %s", why)
	}
	if path, ok := localPath(raw); ok {
		abs, err := filepath.Abs(path)
		if err != nil {
			return config.Source{}, err
		}
		return config.Source{ID: abs, URL: abs}, nil
	}

	var host, path, cloneURL string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return bad("it is not a valid URL") // the parse error could echo a token
		}
		_, hasPassword := u.User.Password()
		switch {
		case u.Scheme != "https" && u.Scheme != "ssh":
			return bad("only https, ssh and local repos are supported")
		case hasPassword || (u.Scheme == "https" && u.User != nil):
			return bad("it contains credentials, which skl would have to store; let git's credential helper or SSH supply them")
		case u.RawQuery != "" || u.Fragment != "":
			return bad("it must not contain ? or #")
		}
		host, path, cloneURL = u.Hostname(), u.Path, raw
	} else if m := scpRE.FindStringSubmatch(raw); m != nil {
		host, path, cloneURL = m[1], m[2], raw
	} else {
		var ok bool
		host, path, ok = strings.Cut(raw, "/")
		if !ok || !strings.Contains(host, ".") {
			return bad("expected something like github.com/owner/repo or git@github.com:owner/repo.git")
		}
		path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
		cloneURL = "git@" + host + ":" + path + ".git"
	}

	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if !hostRE.MatchString(host) {
		return bad("the host name is not valid")
	}
	for seg := range strings.SplitSeq(path, "/") {
		if !segmentRE.MatchString(seg) {
			return bad("the path should look like owner/repo")
		}
	}
	return config.Source{ID: host + "/" + path, URL: cloneURL}, nil
}

func localPath(raw string) (string, bool) {
	if rest, ok := strings.CutPrefix(raw, "file://"); ok {
		return rest, strings.HasPrefix(rest, "/")
	}
	if rest, ok := strings.CutPrefix(raw, "~/"); ok {
		home, err := os.UserHomeDir()
		return filepath.Join(home, rest), err == nil
	}
	return raw, filepath.IsAbs(raw) || raw == "." || strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, "../")
}

// SameID compares IDs the way GitHub does, ignoring case.
func SameID(a, b string) bool { return strings.EqualFold(a, b) }

// Dir is where a source is cloned. The host and owner are part of the path so
// two people's repos with the same name don't collide.
func Dir(home string, s config.Source) string {
	root := filepath.Join(home, ".skilllab", "sources")
	if filepath.IsAbs(s.ID) {
		sum := sha256.Sum256([]byte(s.ID))
		return filepath.Join(root, "local", filepath.Base(s.ID)+"-"+hex.EncodeToString(sum[:4]))
	}
	return filepath.Join(root, filepath.FromSlash(strings.ToLower(s.ID)))
}

// SkillDir returns the folder of a skill in a cloned source, if it has one. It
// looks at the folder rather than index.json, so a stale index can't hide a skill.
func SkillDir(sourceDir, name string) (string, bool) {
	dir := sourceDir
	for _, part := range []string{"skills", name} {
		dir = filepath.Join(dir, part)
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return "", false
		}
	}
	_, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	return dir, err == nil
}

// Git runs git commands.
type Git struct {
	// NoPrompt makes git fail instead of waiting for a password.
	NoPrompt bool
}

// Clone clones s into dir, or does nothing if it is already there.
func (g Git) Clone(s config.Source, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_, err := g.run("", "clone", "--quiet", "--", s.URL, dir)
	return err
}

// Pull fast-forwards the clone in dir. There is nothing to pull while the remote
// repo is still empty.
func (g Git) Pull(dir string) error {
	_, err := g.run(dir, "pull", "--quiet", "--ff-only")
	if err != nil {
		if heads, lsErr := g.run(dir, "ls-remote", "--quiet", "--heads", "origin"); lsErr == nil && heads == "" {
			return nil
		}
	}
	return err
}

// publishPaths is everything Publish may commit. Other changes in the repo, and
// clutter, are left for the user.
var publishPaths = []string{"--", "skills", "index.json", ":(exclude,glob)**/.DS_Store", ":(exclude,glob)**/__pycache__/**"}

// Commit commits the skills and index in dir, and returns the skills that
// changed. An empty message gets one naming them. committed is false if there
// was nothing to commit.
func (g Git) Commit(dir, message string) (skills []string, committed bool, err error) {
	if _, err := g.run(dir, append([]string{"add", "--all"}, publishPaths...)...); err != nil {
		return nil, false, err
	}
	out, err := g.run(dir, append([]string{"diff", "--cached", "--relative", "--name-only", "--no-renames", "-z"}, publishPaths...)...)
	if err != nil || out == "" {
		return nil, false, err
	}
	for path := range strings.SplitSeq(out, "\x00") {
		if parts := strings.Split(path, "/"); len(parts) > 2 && !slices.Contains(skills, parts[1]) {
			skills = append(skills, parts[1])
		}
	}
	if message == "" {
		message = "Update skills: " + strings.Join(skills, ", ")
		if len(skills) == 0 {
			message = "Rebuild index.json"
		}
	}
	_, err = g.run(dir, append([]string{"commit", "--quiet", "-m", message}, publishPaths...)...)
	return skills, err == nil, err
}

// Push pushes the current branch and reports whether there was anything to push.
func (g Git) Push(dir string) (bool, error) {
	if ahead, err := g.run(dir, "rev-list", "--count", "@{upstream}..HEAD"); err == nil && ahead == "0" {
		return false, nil
	}
	_, err := g.run(dir, "push", "--quiet", "--set-upstream", "origin", "HEAD")
	return err == nil, err
}

// DropIndex undoes local changes to index.json, which is generated, so they
// can't get in the way of a pull.
func (g Git) DropIndex(dir string) error {
	if _, err := g.run(dir, "cat-file", "-e", "HEAD:./index.json"); err != nil {
		if err := os.Remove(filepath.Join(dir, "index.json")); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	_, err := g.run(dir, "checkout", "--quiet", "HEAD", "--", "index.json")
	return err
}

// run returns what git printed to stdout.
func (g Git) run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	for _, kv := range os.Environ() {
		// Set when skl runs inside a git hook; they would redirect our commands
		// to the wrong repo.
		name, _, _ := strings.Cut(kv, "=")
		if name != "GIT_DIR" && name != "GIT_WORK_TREE" && name != "GIT_INDEX_FILE" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if g.NoPrompt {
		cmd.Stdin = nil
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("git is not installed")
	} else if err != nil {
		return "", fmt.Errorf("git %s failed: %w\n%s", args[0], err, strings.TrimSpace(stdout.String()+stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// LastChange returns the committer date of the last change anywhere in a skill.
func (g Git) LastChange(dir, name string) (string, error) {
	date, err := g.run(dir, "log", "-1", "--format=%cI", "HEAD", "--", "skills/"+name)
	if err != nil {
		// A newly initialized skills repo can have no commits yet.
		if refs, e := g.run(dir, "for-each-ref", "--count=1"); e == nil && refs == "" {
			return "", nil
		}
	}
	return date, err
}

// SkillModified checks for uncommitted changes without refreshing the index.
func (g Git) SkillModified(dir, name string) (bool, error) {
	out, err := g.run(dir, "--no-optional-locks", "status", "--porcelain", "--", "skills/"+name)
	return out != "", err
}

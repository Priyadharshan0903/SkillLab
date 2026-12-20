package cli

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/examples"
	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// Replaced in tests, which have no terminal to type into.
var (
	stdin      io.Reader = os.Stdin
	isTerminal           = func() bool {
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false // a pipe or a file
		}
		// /dev/null is a character device too, and it is what agents often give a command.
		null, err := os.Stat(os.DevNull)
		return err != nil || !os.SameFile(info, null)
	}
)

// fileChange is a file that skl setup wrote, or would write, outside the skills folders.
type fileChange struct {
	Action string `json:"action"` // created, updated or unchanged; "would ..." for --dry-run
	Path   string `json:"path"`
	Diff   string `json:"diff,omitempty"`
}

// fileEdit is one planned change to an agent's file.
type fileEdit struct {
	path   string
	old    []byte // nil when the file doesn't exist yet
	new    []byte
	backup bool // keep the old content in path + ".skl-backup" first
}

func (e fileEdit) changed() bool {
	if e.old == nil {
		return e.new != nil
	}
	return !bytes.Equal(e.old, e.new)
}

func (e fileEdit) action() string {
	switch {
	case !e.changed():
		return "unchanged"
	case e.old == nil:
		return "created"
	}
	return "updated"
}

// agentEdits plans the changes setup makes to Claude Code's files. It writes nothing.
func (a *app) agentEdits(hook, claudeMD, uninstall bool) ([]fileEdit, error) {
	var edits []fileEdit
	dir := target.ClaudeDir(a.home)
	if hook {
		path := filepath.Join(dir, "settings.json")
		old, err := readIfAny(path)
		if err != nil {
			return nil, err
		}
		var out []byte
		if uninstall {
			out, _, err = agentcfg.RemoveSessionHook(old)
		} else {
			out, _, err = agentcfg.SetSessionHook(old, agentcfg.HookCommand)
		}
		if err != nil {
			return nil, err
		}
		if uninstall && old == nil {
			out = nil // nothing to remove from a file that isn't there
		}
		// Keep the user's original once, before skl first changes it. Uninstall has
		// nothing of the user's to keep that the first backup doesn't already hold.
		edits = append(edits, fileEdit{path: path, old: old, new: out, backup: old != nil && !uninstall})
	}
	if claudeMD {
		path := filepath.Join(dir, "CLAUDE.md")
		old, err := readIfAny(path)
		if err != nil {
			return nil, err
		}
		var out string
		if uninstall {
			out, _, err = agentcfg.RemoveBlock(string(old))
		} else {
			out, _, err = agentcfg.SetBlock(string(old), string(examples.ClaudeBlock))
		}
		if err != nil {
			return nil, err
		}
		edit := fileEdit{path: path, old: old, new: []byte(out)}
		if uninstall && old == nil {
			edit.new = nil
		}
		edits = append(edits, edit)
	}
	return edits, nil
}

// previewEdits lists the planned changes, with a diff for each one that changes something.
func previewEdits(edits []fileEdit, prefix string) []fileChange {
	var out []fileChange
	for _, e := range edits {
		c := fileChange{Action: e.action(), Path: e.path}
		if e.changed() {
			c.Action = prefix + c.Action
			c.Diff = diffLines(string(e.old), string(e.new))
		}
		out = append(out, c)
	}
	return out
}

func anyChanged(edits []fileEdit) bool {
	for _, e := range edits {
		if e.changed() {
			return true
		}
	}
	return false
}

// applyEdits writes the planned changes and records what it did.
func (a *app) applyEdits(edits []fileEdit) error {
	for _, e := range edits {
		if !e.changed() {
			a.files = append(a.files, fileChange{Action: "unchanged", Path: e.path})
			continue
		}
		if e.backup {
			// Keys come back sorted, so keep the original once.
			if backup := e.path + ".skl-backup"; !exists(backup) {
				if err := os.WriteFile(backup, e.old, 0o644); err != nil {
					return err
				}
				a.files = append(a.files, fileChange{Action: "created", Path: backup})
			}
		}
		if err := os.MkdirAll(filepath.Dir(e.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(e.path, e.new, 0o644); err != nil {
			return err
		}
		a.files = append(a.files, fileChange{Action: e.action(), Path: e.path})
	}
	return nil
}

// confirmEdits shows what will change and asks before writing. It returns false
// when the user says no. Without a terminal it refuses, unless --yes was given.
func (a *app) confirmEdits(changes []fileChange) (bool, error) {
	if a.json || !isTerminal() {
		return false, errors.New("this edits your agent's files, so it needs a yes: run it in a terminal to confirm, add --yes, or use --dry-run to preview")
	}
	for _, c := range changes {
		if c.Action != "unchanged" {
			a.printf("%s  %s\n%s", c.Action, a.short(c.Path), c.Diff)
		}
	}
	a.printf("Make these changes? [y/N] ")
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// readIfAny returns a file's content, or nil if it doesn't exist yet.
func readIfAny(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

type check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Path string `json:"path"`
}

// setupShow reports what setup has installed, without changing anything.
func (a *app) setupShow() error {
	dir := target.ClaudeDir(a.home)
	settings, err := readIfAny(filepath.Join(dir, "settings.json"))
	if err != nil {
		return err
	}
	notes, err := readIfAny(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		return err
	}
	skillIn := func(agent string) string {
		return filepath.Join(target.Path(a.home, true, agent), metaSkill, "SKILL.md")
	}
	checks := []check{
		{"skilllab skill for Claude Code", exists(skillIn("claude-code")), skillIn("claude-code")},
		{"skilllab skill for Codex and Cursor", exists(skillIn("codex")), skillIn("codex")},
		{"session hook (--hook)", agentcfg.HasHook(settings), filepath.Join(dir, "settings.json")},
		{"CLAUDE.md note (--claude-md)", agentcfg.HasBlock(string(notes)), filepath.Join(dir, "CLAUDE.md")},
	}
	ok := true
	for _, c := range checks {
		ok = ok && c.OK
	}
	a.print(map[string]any{"ok": ok, "claude_dir": dir, "checks": checks}, func() {
		a.printf("Claude Code folder: %s\n", a.short(dir))
		for _, c := range checks {
			mark := "[--]"
			if c.OK {
				mark = "[ok]"
			}
			a.printf("%s %s  %s\n", mark, c.Name, a.short(c.Path))
		}
	})
	return nil
}

func (a *app) printEdits(changes []fileChange) {
	for _, c := range changes {
		a.printf("%-14s  %s\n%s", c.Action, a.short(c.Path), c.Diff)
	}
}

// skillFolders lists the global skilllab copies that --uninstall would remove.
func (a *app) skillFolders() []fileChange {
	var out []fileChange
	seen := map[string]bool{}
	for _, agent := range a.machine.Agents {
		path := filepath.Join(target.Path(a.home, true, agent), metaSkill)
		if !seen[path] && exists(path) {
			seen[path] = true
			out = append(out, fileChange{Action: "removed", Path: path})
		}
	}
	return out
}

func prefixed(changes []fileChange, prefix string) []fileChange {
	out := make([]fileChange, len(changes))
	for i, c := range changes {
		c.Action = prefix + c.Action
		out[i] = c
	}
	return out
}

package cli

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/examples"
	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	actionCreated   = "created"
	actionUpdated   = "updated"
	actionUnchanged = "unchanged"

	backupSuffix = ".skl-backup"
)

var (
	stdin      io.Reader = os.Stdin
	isTerminal           = stdinIsTerminal
)

type fileChange struct {
	Action string `json:"action"`
	Path   string `json:"path"`
	Diff   string `json:"diff,omitempty"`
}

type fileEdit struct {
	path       string
	oldContent []byte
	newContent []byte
	keepBackup bool
}

func (e fileEdit) action() string {
	switch {
	case bytes.Equal(e.oldContent, e.newContent):
		return actionUnchanged
	case e.oldContent == nil:
		return actionCreated
	}
	return actionUpdated
}

func claudeFilePaths(claudeDir string) (settings, note string) {
	return filepath.Join(claudeDir, "settings.json"), filepath.Join(claudeDir, "CLAUDE.md")
}

type separateHook struct {
	agent     string
	agentName string
	flag      string
	path      string
	file      agentcfg.SessionHookFile
	enabled   *bool
}

func (a *app) separateHooks(options *setupOptions) []separateHook {
	codexPath := filepath.Join(target.CodexDir(a.home), "hooks.json")
	cursorPath := filepath.Join(a.home, ".cursor", "hooks.json")
	qwenPath := filepath.Join(target.QwenDir(a.home), "settings.json")
	droidPath := filepath.Join(a.home, ".factory", "hooks.json")
	kimiPath := filepath.Join(target.KimiDir(a.home), "config.toml")
	antigravityPath := filepath.Join(target.AntigravityConfigDir(a.home), "hooks.json")
	return []separateHook{
		{target.Codex, "Codex", "--codex-hook", codexPath, agentcfg.CodexHooks, &options.codexHook},
		{target.Cursor, "Cursor", "--cursor-hook", cursorPath, agentcfg.CursorHooks, &options.cursorHook},
		{target.Qwen, "Qwen Code", "--qwen-hook", qwenPath, agentcfg.QwenSettings, &options.qwenHook},
		{target.Droid, "Factory Droid", "--droid-hook", droidPath, agentcfg.DroidHooks, &options.droidHook},
		{target.Kimi, "Kimi Code", "--kimi-hook", kimiPath, agentcfg.KimiConfig, &options.kimiHook},
		{target.Antigravity, "Antigravity", "--antigravity-hook", antigravityPath, agentcfg.AntigravityHooks, &options.antigravityHook},
	}
}

// anySeparateHook reports whether an option asks for a hook other than
// Claude Code's.
func (a *app) anySeparateHook(options *setupOptions) bool {
	for _, hook := range a.separateHooks(options) {
		if *hook.enabled {
			return true
		}
	}
	return false
}

func (h separateHook) installed() (bool, error) {
	content, err := readFileIfExists(h.path)
	return h.file.HasSessionHook(content), err
}

func (a *app) planAgentEdits(options setupOptions, uninstall bool) ([]fileEdit, error) {
	settingsPath, notePath := claudeFilePaths(target.ClaudeDir(a.home))
	var edits []fileEdit
	if options.hook {
		edit, err := planHookEdit(settingsPath, agentcfg.ClaudeSettings, uninstall)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	if options.claudeNote {
		edit, err := planEdit(notePath, func(text []byte) ([]byte, error) {
			if uninstall {
				return removeNote(text)
			}
			updated, err := agentcfg.SetNote(string(text), string(examples.ClaudeNote))
			return []byte(updated), err
		})
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	for _, hook := range a.separateHooks(&options) {
		if !*hook.enabled {
			continue
		}
		edit, err := planHookEdit(hook.path, hook.file, uninstall)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	if options.codexPrompt {
		edits, err := addCodexPromptEdit(edits, filepath.Join(target.CodexDir(a.home), "hooks.json"), uninstall)
		return edits, err
	}
	return edits, nil
}

func removeNote(text []byte) ([]byte, error) {
	updated, err := agentcfg.RemoveNote(string(text))
	return []byte(updated), err
}

func planHookEdit(path string, file agentcfg.SessionHookFile, uninstall bool) (fileEdit, error) {
	if uninstall {
		return planEdit(path, file.RemoveSessionHook)
	}
	edit, err := planEdit(path, file.SetSessionHook)
	edit.keepBackup = edit.oldContent != nil
	return edit, err
}

func planEdit(path string, update func(content []byte) ([]byte, error)) (fileEdit, error) {
	oldContent, err := readFileIfExists(path)
	if err != nil {
		return fileEdit{}, err
	}
	newContent, err := update(oldContent)
	return fileEdit{path: path, oldContent: oldContent, newContent: newContent}, err
}

func describeEdits(edits []fileEdit) []fileChange {
	var changes []fileChange
	for _, edit := range edits {
		change := fileChange{Action: edit.action(), Path: edit.path}
		if change.Action != actionUnchanged {
			change.Diff = diffLines(string(edit.oldContent), string(edit.newContent))
		}
		changes = append(changes, change)
	}
	return changes
}

func writeEdits(edits []fileEdit) ([]fileChange, error) {
	var written []fileChange
	for _, edit := range edits {
		if edit.action() != actionUnchanged {
			if backupPath := edit.path + backupSuffix; edit.keepBackup && !fileio.Exists(backupPath) {
				if err := writeBackup(edit.path, backupPath, edit.oldContent); err != nil {
					return nil, err
				}
				written = append(written, fileChange{Action: actionCreated, Path: backupPath})
			}
			if err := os.MkdirAll(filepath.Dir(edit.path), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(edit.path, edit.newContent, 0o644); err != nil {
				return nil, err
			}
		}
		written = append(written, fileChange{Action: edit.action(), Path: edit.path})
	}
	return written, nil
}

func writeBackup(originalPath, backupPath string, content []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(originalPath); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(backupPath, content, mode); err != nil {
		return err
	}
	return os.Chmod(backupPath, mode)
}

func (a *app) previewChanges(changes []fileChange) {
	previews := withActionPrefix(changes, "would be ")
	a.print(map[string]any{"ok": true, "dry_run": true, "files": previews}, func() {
		if len(previews) == 0 {
			a.printf("Nothing to preview: --dry-run shows what the hook, --claude-md and --uninstall options would change.\n")
		}
		for _, preview := range previews {
			a.printf("%-14s  %s\n%s", preview.Action, a.shortPath(preview.Path), preview.Diff)
		}
	})
}

func (a *app) confirmChanges(changes []fileChange, alreadyConfirmed bool) (bool, error) {
	pending := slices.DeleteFunc(slices.Clone(changes), func(change fileChange) bool { return change.Action == actionUnchanged })
	if alreadyConfirmed || len(pending) == 0 {
		return true, nil
	}
	if a.json || !isTerminal() {
		return false, errors.New("this edits your agent's files, so it needs a yes: run it in a terminal to confirm, add --yes, or use --dry-run to preview")
	}
	for _, change := range withActionPrefix(pending, "will be ") {
		a.printf("%s  %s\n%s", change.Action, a.shortPath(change.Path), change.Diff)
	}
	a.printf("Make these changes? [y/N] ")
	answer, _ := bufio.NewReader(stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func withActionPrefix(changes []fileChange, prefix string) []fileChange {
	prefixed := slices.Clone(changes)
	for i := range prefixed {
		if prefixed[i].Action != actionUnchanged {
			prefixed[i].Action = prefix + prefixed[i].Action
		}
	}
	return prefixed
}

func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	devNull, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, devNull)
}

// addCodexPromptEdit adds the prompt hook to Codex's hooks.json. When the
// session hook already edits that file, it builds on that edit, so both
// changes show as one diff and one write.
func addCodexPromptEdit(edits []fileEdit, path string, uninstall bool) ([]fileEdit, error) {
	update := agentcfg.CodexPromptHooks.SetSessionHook
	if uninstall {
		update = agentcfg.CodexPromptHooks.RemoveSessionHook
	}
	for i := range edits {
		if edits[i].path == path {
			newContent, err := update(edits[i].newContent)
			edits[i].newContent = newContent
			return edits, err
		}
	}
	edit, err := planHookEdit(path, agentcfg.CodexPromptHooks, uninstall)
	return append(edits, edit), err
}

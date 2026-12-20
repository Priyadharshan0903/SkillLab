package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Priyadharshan0903/SkillLab/examples"
	"github.com/Priyadharshan0903/SkillLab/internal/agentcfg"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// fileChange is a file that skl setup wrote outside the skills folders.
type fileChange struct {
	Action string `json:"action"` // created, updated or unchanged
	Path   string `json:"path"`
}

// writeManaged writes data to path unless it is already there, and records the result.
func (a *app) writeManaged(path string, data []byte, mode os.FileMode) error {
	old, err := os.ReadFile(path)
	action := "updated"
	switch {
	case errors.Is(err, fs.ErrNotExist):
		action = "created"
	case err != nil:
		return err
	case bytes.Equal(old, data):
		a.files = append(a.files, fileChange{"unchanged", path})
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	a.files = append(a.files, fileChange{action, path})
	return os.Chmod(path, mode)
}

// readIfAny returns a file's content, or nil if it doesn't exist yet.
func readIfAny(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// setupHook installs the session script and points Claude Code's settings at it.
// Running it again refreshes both, so a newer skl can replace an older script.
func (a *app) setupHook() error {
	script := filepath.Join(a.home, ".skilllab", "hooks", "session.sh")
	settings := filepath.Join(target.ClaudeDir(a.home), "settings.json")

	// Check the settings first, so a file skl can't read changes nothing.
	old, err := readIfAny(settings)
	if err != nil {
		return err
	}
	out, changed, err := agentcfg.SetSessionHook(old, `sh "`+script+`"`)
	if err != nil {
		return err
	}
	if err := a.writeManaged(script, examples.SessionHook, 0o755); err != nil {
		return err
	}
	if !changed {
		a.files = append(a.files, fileChange{"unchanged", settings})
		return nil
	}
	action := "created"
	if old != nil {
		action = "updated"
		// Keys come back sorted, so keep the original once.
		if backup := settings + ".skl-backup"; !exists(backup) {
			if err := os.WriteFile(backup, old, 0o644); err != nil {
				return err
			}
			a.files = append(a.files, fileChange{"created", backup})
		}
	}
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(settings, out, 0o644); err != nil {
		return err
	}
	a.files = append(a.files, fileChange{action, settings})
	return nil
}

// setupClaudeMD sets skl's note in Claude Code's CLAUDE.md, between its markers.
func (a *app) setupClaudeMD() error {
	path := filepath.Join(target.ClaudeDir(a.home), "CLAUDE.md")
	old, err := readIfAny(path)
	if err != nil {
		return err
	}
	out, changed, err := agentcfg.SetBlock(string(old), string(examples.ClaudeBlock))
	if err != nil {
		return err
	}
	if !changed {
		a.files = append(a.files, fileChange{"unchanged", path})
		return nil
	}
	action := "updated"
	if old == nil {
		action = "created"
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return err
	}
	a.files = append(a.files, fileChange{action, path})
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

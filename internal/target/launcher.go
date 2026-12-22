package target

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

const maxLauncherDescription = 200

// Launcher is a small skill that puts a library skill's name in an agent's menu.
// It holds no instructions of its own: it tells the agent to read the library skill.
type Launcher struct {
	Name        string
	Description string
	Source      string
	// Dir is the library skill's folder, written the way the agent should see it.
	Dir string
}

const launcherTemplate = `---
name: %[1]s
description: %[2]s
disable-model-invocation: true
allowed-tools: Read(%[3]s/**)
---

This is a launcher. It has no instructions of its own.

1. If this project has its own copy, in ` + "`.claude/skills/%[1]s`" + ` or ` + "`.agents/skills/%[1]s`" + ` at the project's root, use that folder. Otherwise use this one:

   %[3]s

2. Read ` + "`SKILL.md`" + ` in that folder now and follow it for the user's request. Paths it mentions, such as ` + "`scripts/`" + ` and ` + "`references/`" + `, are inside that folder.

If the file is missing, tell the user to run ` + "`skl update`" + ` and stop. Read a script before you run it.
`

// launcherPolicy is how Codex is told to use a skill only when the user names it.
const launcherPolicy = "policy:\n  allow_implicit_invocation: false\n"

func (l Launcher) write(dir string) error {
	description, err := json.Marshal(shorten(l.Description, maxLauncherDescription))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		return err
	}
	content := fmt.Appendf(nil, launcherTemplate, l.Name, description, filepath.ToSlash(l.Dir))
	return errors.Join(
		os.WriteFile(filepath.Join(dir, skill.FileName), content, 0o644),
		os.WriteFile(filepath.Join(dir, "agents", "openai.yaml"), []byte(launcherPolicy), 0o644),
	)
}

func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// SyncLaunchers makes the launchers in a folder match wanted. It leaves every
// other skill alone, including a launcher that was edited by hand.
func SyncLaunchers(folder *Folder, wanted map[string]Launcher) ([]Action, error) {
	existing, err := launcherNames(folder.Path)
	if err != nil {
		return nil, err
	}
	names := slices.Concat(existing, slices.Collect(maps.Keys(wanted)))
	slices.Sort(names)
	var actions []Action
	for _, name := range slices.Compact(names) {
		launcher, isWanted := wanted[name]
		action := Action{Skill: name, Agents: folder.Agents, Path: filepath.Join(folder.Path, name), Source: launcher.Source}
		if !isWanted {
			action.Kind = Removed
			if err := os.RemoveAll(action.Path); err != nil {
				return actions, err
			}
			actions = append(actions, action)
			continue
		}
		isOurs := slices.Contains(existing, name)
		if !isOurs && fileio.Exists(action.Path) {
			continue
		}
		if action.Kind, err = installLauncher(launcher, action.Path, isOurs); err != nil {
			return actions, fmt.Errorf("%s: %w", name, err)
		}
		actions = append(actions, action)
	}
	return actions, nil
}

func installLauncher(launcher Launcher, path string, exists bool) (Kind, error) {
	draft, err := os.MkdirTemp("", "skl-launcher-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(draft)
	if err := launcher.write(draft); err != nil {
		return "", err
	}
	hash, err := skill.Hash(draft)
	if err != nil {
		return "", err
	}
	kind := Installed
	if exists {
		if current, err := skill.Hash(path); err == nil && current == hash {
			return Unchanged, nil
		}
		kind = Updated
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return kind, skill.Replace(draft, path, filepath.Dir(filepath.Dir(path)), func(dir string) error {
		return fileio.WriteJSON(filepath.Join(dir, skill.LauncherFile), marker{Source: launcher.Source, Hash: hash})
	})
}

// PlanLauncherRemovals lists the launchers in these folders for Apply to remove.
func PlanLauncherRemovals(folders []*Folder) ([]Action, error) {
	var actions []Action
	for _, folder := range folders {
		names, err := launcherNames(folder.Path)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			actions = append(actions, Action{Skill: name, Kind: Removed, Agents: folder.Agents, Path: filepath.Join(folder.Path, name)})
		}
	}
	return actions, nil
}

func launcherNames(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && isLauncher(filepath.Join(folder, entry.Name())) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// isLauncher reports whether skl made this folder as a launcher and nobody has edited it.
func isLauncher(dir string) bool {
	var made marker
	if err := fileio.ReadJSON(filepath.Join(dir, skill.LauncherFile), &made); err != nil {
		return false
	}
	hash, err := skill.Hash(dir)
	return err == nil && hash == made.Hash
}

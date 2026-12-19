package target

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

// Kind is what happens to one installed skill.
type Kind string

const (
	Installed Kind = "installed"
	Updated   Kind = "updated"
	Unchanged Kind = "unchanged"
	Removed   Kind = "removed"
	// Conflict means the folder was left alone; Reason says why.
	Conflict Kind = "conflict"
)

// Action is one planned change to an agent folder.
type Action struct {
	Skill  string   `json:"skill"`
	Kind   Kind     `json:"action"`
	Agents []string `json:"agents"`
	Path   string   `json:"path"`
	Source string   `json:"source,omitempty"`
	// Scripts are runnable files being installed. skl never runs them.
	Scripts []string `json:"scripts,omitempty"`
	Reason  string   `json:"reason,omitempty"`

	from string
}

type marker struct {
	Source string `json:"source"`
	Hash   string `json:"hash"`
}

type state int

const (
	absent    state = iota
	unmanaged       // no marker: not ours, never touched
	clean           // ours, as installed
	edited          // ours, but changed since
)

// inspect reports the state of an installed skill and its current hash.
func inspect(dir string) (state, string, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return absent, "", nil
	} else if err != nil {
		return 0, "", err
	}
	if !info.IsDir() {
		return unmanaged, "", nil
	}
	var m marker
	err = config.ReadJSON(filepath.Join(dir, skill.MarkerFile), &m, false)
	if errors.Is(err, fs.ErrNotExist) {
		return unmanaged, "", nil
	}
	// A broken marker or an unreadable file means we can't prove the copy is
	// untouched, so treat it as edited.
	hash, hashErr := skill.Hash(dir)
	if err != nil || hashErr != nil || hash != m.Hash {
		return edited, hash, nil
	}
	return clean, hash, nil
}

// Plan works out how to make each folder match what it wants, changing nothing.
// only limits it to some skills; nil means all. force allows replacing copies
// that were edited after install, but never folders skl didn't install.
func Plan(folders []*Folder, only []string, force bool) ([]Action, error) {
	var out []Action
	for _, f := range folders {
		names, err := candidates(f, only)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			a, err := plan(f, name, force)
			if err != nil {
				return nil, err
			}
			if a != nil {
				out = append(out, *a)
			}
		}
	}
	return out, nil
}

func candidates(f *Folder, only []string) ([]string, error) {
	names := slices.Collect(maps.Keys(f.Want))
	entries, err := os.ReadDir(f.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if only != nil {
		names = slices.DeleteFunc(names, func(n string) bool { return !slices.Contains(only, n) })
	}
	return names, nil
}

func plan(f *Folder, name string, force bool) (*Action, error) {
	want, wanted := f.Want[name]
	a := &Action{Skill: name, Agents: f.Agents, Path: filepath.Join(f.Path, name), Source: want.Source, from: want.Dir}
	st, current, err := inspect(a.Path)
	if err != nil {
		return nil, err
	}
	if !wanted {
		switch {
		case st == absent || st == unmanaged:
			return nil, nil
		case st == edited && !force:
			a.Kind, a.Reason = Conflict, "no longer wanted, but edited since it was installed; save your edits, then use --force to remove it"
		default:
			a.Kind = Removed
		}
		return a, nil
	}

	hash, err := skill.Hash(want.Dir)
	if err != nil {
		return nil, err
	}
	switch {
	case st == unmanaged:
		a.Kind, a.Reason = Conflict, "a skill with this name is already there and skl didn't install it; move or delete it first"
		return a, nil
	case st != absent && current == hash:
		a.Kind = Unchanged
		return a, nil
	case st == edited && !force:
		a.Kind, a.Reason = Conflict, "edited since it was installed; copy your edits to the skills repo, then use --force to replace it"
		return a, nil
	case st == absent:
		a.Kind = Installed
	default:
		a.Kind = Updated
	}
	a.Scripts, err = skill.Scripts(want.Dir)
	return a, err
}

// Apply carries out a plan.
func Apply(actions []Action) error {
	for _, a := range actions {
		var err error
		switch a.Kind {
		case Installed, Updated:
			err = install(a)
		case Removed:
			err = os.RemoveAll(a.Path)
		case Unchanged:
			err = writeMarker(a.Path, a.Source)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", a.Skill, err)
		}
	}
	return nil
}

// install builds the new copy next to the skills folder and then swaps it in, so
// an agent never sees a half-written skill and a failure keeps the old copy.
func install(a Action) error {
	folder := filepath.Dir(a.Path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(folder), ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	next, old := filepath.Join(tmp, "new"), filepath.Join(tmp, "old")
	if err := skill.Copy(a.from, next); err != nil {
		return err
	}
	// Installed copies are rebuilt from .skilllab.json, so keep them out of the
	// project's git history.
	if err := os.WriteFile(filepath.Join(next, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return err
	}
	if err := writeMarker(next, a.Source); err != nil {
		return err
	}
	if a.Kind == Updated {
		if err := os.Rename(a.Path, old); err != nil {
			return err
		}
	}
	if err := os.Rename(next, a.Path); err != nil {
		if a.Kind == Updated {
			err = errors.Join(err, os.Rename(old, a.Path))
		}
		return err
	}
	return nil
}

func writeMarker(dir, source string) error {
	hash, err := skill.Hash(dir)
	if err != nil {
		return err
	}
	path, next := filepath.Join(dir, skill.MarkerFile), marker{Source: source, Hash: hash}
	var old marker
	if err := config.ReadJSON(path, &old, false); err == nil && old == next {
		return nil
	}
	return config.WriteJSON(path, next)
}

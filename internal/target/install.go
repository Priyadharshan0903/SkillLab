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
			a.Kind, a.Reason = Conflict, "edited since it was installed; keep the edits with skl import --force on this folder, then remove it with --force"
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
		a.Kind, a.Reason = Conflict, "edited since it was installed; keep the edits with skl import --force on this folder, or drop them with --force"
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
	// Check all destinations before changing any installed copies. A later
	// failure during copying or replacement can still leave partial changes.
	var created []string
	defer func() {
		for _, dir := range slices.Backward(created) {
			// Remove only empty directories we created. Never remove a tree.
			if info, err := os.Lstat(dir); err == nil && info.IsDir() {
				_ = os.Remove(dir)
			}
		}
	}()
	checked := map[string]bool{}
	for _, a := range actions {
		if a.Kind != Installed && a.Kind != Updated {
			continue
		}
		folder := filepath.Dir(a.Path)
		if !checked[folder] {
			if err := prepareFolder(folder, &created); err != nil {
				return fmt.Errorf("%s: %w", a.Skill, err)
			}
			checked[folder] = true
		}
	}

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

// prepareFolder checks both the staging parent and the final skills folder,
// including whether a directory can be moved between them as skill.Place does.
func prepareFolder(folder string, created *[]string) error {
	if err := ensureDir(folder, created); err != nil {
		return err
	}
	dest, err := os.MkdirTemp(folder, ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(dest)
	stage, err := os.MkdirTemp(filepath.Dir(folder), ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	probe := filepath.Join(dest, "probe")
	if err := os.Rename(stage, probe); err != nil {
		_ = os.Remove(stage)
		return err
	}
	return os.Remove(probe)
}

// Track only directories this call created so pre-existing folders survive.
func ensureDir(dir string, created *[]string) error {
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := ensureDir(parent, created); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	*created = append(*created, dir)
	return nil
}

func install(a Action) error {
	folder := filepath.Dir(a.Path)
	// Staged outside the skills folder, where an agent could pick it up.
	return skill.Place(a.from, a.Path, filepath.Dir(folder), func(dir string) error {
		// Installed copies are rebuilt from .skilllab.json, so keep them out of
		// the project's git history.
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644); err != nil {
			return err
		}
		return writeMarker(dir, a.Source)
	})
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

// Compare checks the installed marker before comparing with the remote copy.
// Local edits still matter if someone published identical content elsewhere.
func Compare(path, remote string) (string, error) {
	st, current, err := inspect(path)
	if err != nil {
		return "", err
	}
	switch st {
	case unmanaged:
		return "unmanaged", nil
	case edited:
		return "edited", nil
	}
	if remote == "" {
		return "missing_remote", nil
	}
	if st == absent {
		return "missing", nil
	}
	hash, err := skill.Hash(remote)
	if err != nil {
		return "", err
	}
	if current == hash {
		return "up_to_date", nil
	}
	return "out_of_date", nil
}

// PendingRemovals reports managed copies that sync would remove or protect.
func PendingRemovals(folders []*Folder) ([]Action, error) {
	var out []Action
	for _, f := range folders {
		names, err := candidates(f, nil)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if _, wanted := f.Want[name]; wanted {
				continue
			}
			action, err := plan(f, name, false)
			if err != nil {
				return nil, err
			}
			if action != nil {
				out = append(out, *action)
			}
		}
	}
	return out, nil
}

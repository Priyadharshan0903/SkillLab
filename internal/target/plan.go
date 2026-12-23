package target

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

type Kind string

const (
	Installed Kind = "installed"
	Updated   Kind = "updated"
	Unchanged Kind = "unchanged"
	Removed   Kind = "removed"
	Conflict  Kind = "conflict"
)

const (
	reasonNotOurs        = "a skill with this name is already there and skl didn't install it; move or delete it first"
	reasonEditedOnUpdate = "edited since it was installed; keep the edits with skl import --force on this folder, or drop them with --force"
	reasonEditedOnRemove = "edited since it was installed; keep the edits with skl import --force on this folder, then remove it with --force"
)

type Action struct {
	Skill   string   `json:"skill"`
	Kind    Kind     `json:"action"`
	Agents  []string `json:"agents"`
	Path    string   `json:"path"`
	Source  string   `json:"source,omitempty"`
	Scripts []string `json:"scripts,omitempty"`
	Reason  string   `json:"reason,omitempty"`

	copyFrom string
}

func (a Action) copiesFiles() bool {
	return a.Kind == Installed || a.Kind == Updated
}

type marker struct {
	Source string `json:"source"`
	Hash   string `json:"hash"`
}

type copyState int

const (
	absent copyState = iota
	unmanaged
	untouched
	edited
)

func inspect(dir string) (state copyState, hash string, err error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return absent, "", nil
	}
	if err != nil {
		return absent, "", err
	}
	if !info.IsDir() {
		if IsMenuLink(dir) {
			// An installed copy may take the place of a menu link.
			return absent, "", nil
		}
		return unmanaged, "", nil
	}
	var installed marker
	markerErr := fileio.ReadJSON(filepath.Join(dir, skill.MarkerFile), &installed)
	if errors.Is(markerErr, fs.ErrNotExist) {
		return unmanaged, "", nil
	}
	hash, hashErr := skill.Hash(dir)
	if markerErr != nil || hashErr != nil || hash != installed.Hash {
		return edited, hash, nil
	}
	return untouched, hash, nil
}

func Plan(folders []*Folder, onlyNames []string, force bool) ([]Action, error) {
	return planMatching(folders, force, func(_ *Folder, name string) bool {
		return onlyNames == nil || slices.Contains(onlyNames, name)
	})
}

func PlanRemovals(folders []*Folder) ([]Action, error) {
	return planMatching(folders, false, func(folder *Folder, name string) bool {
		_, wanted := folder.Wanted[name]
		return !wanted
	})
}

func planMatching(folders []*Folder, force bool, include func(folder *Folder, name string) bool) ([]Action, error) {
	var actions []Action
	for _, folder := range folders {
		names, err := skillNames(folder)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if !include(folder, name) {
				continue
			}
			action, err := planSkill(folder, name, force)
			if err != nil {
				return nil, err
			}
			if action != nil {
				actions = append(actions, *action)
			}
		}
	}
	return actions, nil
}

func skillNames(folder *Folder) ([]string, error) {
	entries, err := os.ReadDir(folder.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	names := slices.Collect(maps.Keys(folder.Wanted))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// IsEditedCopy reports whether the action stopped at a copy that was edited after
// skl installed it.
func (a Action) IsEditedCopy() bool {
	return a.Kind == Conflict && a.Reason == reasonEditedOnUpdate
}

func planSkill(folder *Folder, name string, force bool) (*Action, error) {
	wanted, isWanted := folder.Wanted[name]
	action := &Action{
		Skill:    name,
		Agents:   folder.Agents,
		Path:     filepath.Join(folder.Path, name),
		Source:   wanted.Source,
		copyFrom: wanted.Dir,
	}
	state, installedHash, err := inspect(action.Path)
	if err != nil {
		return nil, err
	}
	if !isWanted {
		return planRemoval(action, state, force), nil
	}
	wantedHash, err := skill.Hash(wanted.Dir)
	if err != nil {
		return nil, err
	}
	switch {
	case state == unmanaged:
		action.Kind, action.Reason = Conflict, reasonNotOurs
	case state == absent:
		action.Kind = Installed
	case installedHash == wantedHash:
		action.Kind = Unchanged
	case state == edited && !force:
		action.Kind, action.Reason = Conflict, reasonEditedOnUpdate
	default:
		action.Kind = Updated
	}
	if action.copiesFiles() {
		action.Scripts, err = skill.Scripts(wanted.Dir)
	}
	return action, err
}

func planRemoval(action *Action, state copyState, force bool) *Action {
	if state == absent || state == unmanaged {
		return nil
	}
	if state == edited && !force {
		action.Kind, action.Reason = Conflict, reasonEditedOnRemove
		return action
	}
	action.Kind = Removed
	return action
}

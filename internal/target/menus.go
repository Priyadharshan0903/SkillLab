package target

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A menu link is a symlink in an agent's skills folder that points at a skill
// in a library clone under ~/.skilllab/sources. The agent follows it, so the
// skill shows in its / or $ menu, and a pull changes what it shows at once.

// libraryMarker is the part of a menu link's target that says skl made it.
var libraryMarker = string(filepath.Separator) + filepath.Join(".skilllab", "sources") + string(filepath.Separator)

// IsMenuLink reports whether path is a symlink that points into a library clone.
func IsMenuLink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	destination, err := os.Readlink(path)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(destination) {
		destination = filepath.Join(filepath.Dir(path), destination)
	}
	return strings.Contains(filepath.Clean(destination)+string(filepath.Separator), libraryMarker)
}

// MenuLinkNames lists the menu links in a skills folder.
func MenuLinkNames(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if IsMenuLink(filepath.Join(folder, entry.Name())) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// SyncMenuLinks makes the menu links in folder match wanted, which maps a
// skill name to its folder in a library clone. It never touches a real folder
// or a symlink that points anywhere else, so an installed copy or the user's
// own skill wins over the library's.
func SyncMenuLinks(folder string, wanted map[string]string) ([]Action, error) {
	existing, err := MenuLinkNames(folder)
	if err != nil {
		return nil, err
	}
	names := slices.Concat(existing, slices.Collect(maps.Keys(wanted)))
	slices.Sort(names)
	var actions []Action
	for _, name := range slices.Compact(names) {
		path := filepath.Join(folder, name)
		destination, isWanted := wanted[name]
		ours := slices.Contains(existing, name)
		switch {
		case !isWanted:
			if err := os.Remove(path); err != nil {
				return actions, err
			}
			actions = append(actions, Action{Skill: name, Kind: Removed, Path: path})
		case ours:
			current, _ := os.Readlink(path)
			if current == destination {
				actions = append(actions, Action{Skill: name, Kind: Unchanged, Path: path})
				continue
			}
			if err := os.Remove(path); err != nil {
				return actions, err
			}
			if err := os.Symlink(destination, path); err != nil {
				return actions, err
			}
			actions = append(actions, Action{Skill: name, Kind: Updated, Path: path})
		default:
			if _, err := os.Lstat(path); err == nil {
				continue
			}
			if err := os.MkdirAll(folder, 0o755); err != nil {
				return actions, err
			}
			if err := os.Symlink(destination, path); err != nil {
				return actions, err
			}
			actions = append(actions, Action{Skill: name, Kind: Installed, Path: path})
		}
	}
	return actions, nil
}

// PlanMenuLinkRemovals lists the menu links in these folders for Apply to remove.
func PlanMenuLinkRemovals(folders []*Folder) ([]Action, error) {
	var actions []Action
	for _, folder := range folders {
		names, err := MenuLinkNames(folder.Path)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			actions = append(actions, Action{Skill: name, Kind: Removed, Agents: folder.Agents, Path: filepath.Join(folder.Path, name)})
		}
	}
	return actions, nil
}

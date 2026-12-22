package target

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

func Apply(actions []Action) error {
	var createdFolders []string
	defer func() { removeEmptyFolders(createdFolders) }()

	checkedFolders := map[string]bool{}
	for _, action := range actions {
		folder := filepath.Dir(action.Path)
		if !action.copiesFiles() || checkedFolders[folder] {
			continue
		}
		if err := createFolder(folder, &createdFolders); err != nil {
			return fmt.Errorf("%s: %w", action.Skill, err)
		}
		if err := checkCanMoveInto(folder); err != nil {
			return fmt.Errorf("%s: %w", action.Skill, err)
		}
		checkedFolders[folder] = true
	}
	for _, action := range actions {
		if err := applyAction(action); err != nil {
			return fmt.Errorf("%s: %w", action.Skill, err)
		}
	}
	return nil
}

func applyAction(action Action) error {
	switch action.Kind {
	case Installed, Updated:
		return install(action)
	case Removed:
		err := os.RemoveAll(action.Path)
		if err != nil && fileio.Exists(action.Path) {
			_ = writeMarker(action.Path, action.Source)
		}
		return err
	case Unchanged:
		return writeMarker(action.Path, action.Source)
	}
	return nil
}

func install(action Action) error {
	stagingParent := filepath.Dir(filepath.Dir(action.Path))
	return skill.Replace(action.copyFrom, action.Path, stagingParent, func(dir string) error {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644); err != nil {
			return err
		}
		return writeMarker(dir, action.Source)
	})
}

func writeMarker(dir, source string) error {
	hash, err := skill.Hash(dir)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, skill.MarkerFile)
	current := marker{Source: source, Hash: hash}
	var previous marker
	if err := fileio.ReadJSON(path, &previous); err == nil && previous == current {
		return nil
	}
	return fileio.WriteJSON(path, current)
}

func createFolder(dir string, createdFolders *[]string) error {
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := createFolder(parent, createdFolders); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	*createdFolders = append(*createdFolders, dir)
	return nil
}

func removeEmptyFolders(folders []string) {
	for _, dir := range slices.Backward(folders) {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() {
			_ = os.Remove(dir)
		}
	}
}

func checkCanMoveInto(folder string) error {
	destination, err := os.MkdirTemp(folder, ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(destination)
	staged, err := os.MkdirTemp(filepath.Dir(folder), ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	moved := filepath.Join(destination, "probe")
	if err := os.Rename(staged, moved); err != nil {
		_ = os.Remove(staged)
		return err
	}
	return os.Remove(moved)
}

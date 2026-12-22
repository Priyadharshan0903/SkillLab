package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var scriptExtensions = []string{
	".sh", ".bash", ".zsh", ".fish", ".py", ".rb", ".pl", ".js", ".mjs", ".cjs", ".ts",
	".php", ".lua", ".ps1", ".bat", ".cmd", ".applescript",
}

type skillFile struct {
	relativePath string
	path         string
	executable   bool
}

func listFiles(dir string) ([]skillFile, error) {
	var files []skillFile
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relativePath, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if relativePath == "." {
			return nil
		}
		if entry.IsDir() {
			if isIgnoredFolder(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnoredFile(relativePath) {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is a symlink or special file; skills may only contain regular files", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, skillFile{
			relativePath: filepath.ToSlash(relativePath),
			path:         path,
			executable:   info.Mode()&0o111 != 0,
		})
		return nil
	})
	return files, err
}

func isIgnoredFolder(name string) bool {
	return name == ".git" || name == "__pycache__"
}

func isIgnoredFile(relativePath string) bool {
	name := filepath.Base(relativePath)
	return relativePath == MarkerFile || relativePath == LauncherFile || relativePath == ".gitignore" || name == ".DS_Store" || name == ".git"
}

func Hash(dir string) (string, error) {
	files, err := listFiles(dir)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	for _, file := range files {
		data, err := os.ReadFile(file.path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s\x00%t\x00%d\x00", file.relativePath, file.executable, len(data))
		hash.Write(data)
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func Files(dir string) ([]string, error) {
	files, err := listFiles(dir)
	names := make([]string, len(files))
	for i, file := range files {
		names[i] = file.relativePath
	}
	return names, err
}

func Scripts(dir string) ([]string, error) {
	files, err := listFiles(dir)
	if err != nil {
		return nil, err
	}
	var scripts []string
	for _, file := range files {
		extension := strings.ToLower(filepath.Ext(file.relativePath))
		if file.executable || strings.HasPrefix(file.relativePath, "scripts/") || slices.Contains(scriptExtensions, extension) {
			scripts = append(scripts, file.relativePath)
		}
	}
	return scripts, nil
}

func Replace(source, destination, stagingParent string, finish func(dir string) error) error {
	staging, err := os.MkdirTemp(stagingParent, ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	newCopy, oldCopy := filepath.Join(staging, "new"), filepath.Join(staging, "old")
	if err := copyFiles(source, newCopy); err != nil {
		return err
	}
	if finish != nil {
		if err := finish(newCopy); err != nil {
			return err
		}
	}

	moveErr := os.Rename(destination, oldCopy)
	if moveErr != nil && !errors.Is(moveErr, fs.ErrNotExist) {
		return moveErr
	}
	if err := os.Rename(newCopy, destination); err != nil {
		if moveErr == nil {
			return errors.Join(err, os.Rename(oldCopy, destination))
		}
		return err
	}
	return nil
}

func copyFiles(source, destination string) error {
	files, err := listFiles(source)
	if err != nil {
		return err
	}
	if err := os.Mkdir(destination, 0o755); err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file.path)
		if err != nil {
			return err
		}
		path := filepath.Join(destination, filepath.FromSlash(file.relativePath))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if file.executable {
			mode = 0o755
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			return err
		}
	}
	return nil
}

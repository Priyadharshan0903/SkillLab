package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type file struct {
	rel  string // slash-separated
	path string
	exec bool
}

// files lists a skill's files in a stable order. It leaves out the files skl
// adds to installed copies and clutter that appears from simply using a skill.
func files(dir string) ([]file, error) {
	var out []file
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		switch {
		case rel == ".":
			return nil
		case d.IsDir():
			if d.Name() == ".git" || d.Name() == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		case rel == MarkerFile, rel == ".gitignore", d.Name() == ".DS_Store", d.Name() == ".git":
			return nil
		case !d.Type().IsRegular():
			// A link could pull files from outside the skill, such as SSH keys,
			// into a project.
			return fmt.Errorf("%s is a symlink or special file; skills may only contain regular files", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, file{rel: filepath.ToSlash(rel), path: path, exec: info.Mode()&0o111 != 0})
		return nil
	})
	return out, err
}

// Hash identifies a skill's contents: file names, executable bits and bytes.
func Hash(dir string) (string, error) {
	list, err := files(dir)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range list {
		data, err := os.ReadFile(f.path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%t\x00%d\x00", f.rel, f.exec, len(data))
		h.Write(data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// Copy copies a skill's files from src into dst, which must not exist yet.
func Copy(src, dst string) error {
	list, err := files(src)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	for _, f := range list {
		data, err := os.ReadFile(f.path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if f.exec {
			mode = 0o755
		}
		if err := os.WriteFile(to, data, mode); err != nil {
			return err
		}
	}
	return nil
}

var scriptExts = []string{".sh", ".bash", ".zsh", ".fish", ".py", ".rb", ".pl", ".js", ".mjs", ".cjs", ".ts", ".php", ".lua", ".ps1", ".bat", ".cmd", ".applescript"}

// Scripts lists the files in a skill that an agent could run.
func Scripts(dir string) ([]string, error) {
	list, err := files(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range list {
		if f.exec || strings.HasPrefix(f.rel, "scripts/") || slices.Contains(scriptExts, strings.ToLower(filepath.Ext(f.rel))) {
			out = append(out, f.rel)
		}
	}
	return out, nil
}

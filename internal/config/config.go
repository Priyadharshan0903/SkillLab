// Package config reads and writes skl's JSON files: ~/.skilllab/config.json for
// the machine and .skilllab.json for a project.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ProjectFile is committed in each project.
const ProjectFile = ".skilllab.json"

// Source is a skills repo set up on this machine.
type Source struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Machine is ~/.skilllab/config.json.
type Machine struct {
	Sources []Source `json:"sources"`
	Agents  []string `json:"agents"`
	// Skills are installed globally, for every project on this machine.
	Skills []string `json:"skills"`
}

// Project is .skilllab.json.
type Project struct {
	Sources []string `json:"sources"`
	Agents  []string `json:"agents"`
	Skills  []string `json:"skills"`
}

func machinePath(home string) string { return filepath.Join(home, ".skilllab", "config.json") }

// LoadMachine returns the machine config, or an empty one using every agent.
func LoadMachine(home string, agents []string) (*Machine, error) {
	m := &Machine{}
	err := ReadJSON(machinePath(home), m, true)
	if errors.Is(err, fs.ErrNotExist) {
		m.Agents = agents
		return m, nil
	}
	return m, err
}

func (m *Machine) Save(home string) error {
	out := *m
	if out.Sources == nil {
		out.Sources = []Source{}
	}
	out.Agents, out.Skills = list(m.Agents), list(m.Skills)
	return WriteJSON(machinePath(home), out)
}

// LoadProject returns the project config in root and whether the file exists.
func LoadProject(root string, agents []string) (*Project, bool, error) {
	p := &Project{}
	err := ReadJSON(filepath.Join(root, ProjectFile), p, true)
	if errors.Is(err, fs.ErrNotExist) {
		p.Agents = agents
		return p, false, nil
	}
	return p, true, err
}

func (p *Project) Save(root string) error {
	out := Project{Sources: list(p.Sources), Agents: list(p.Agents), Skills: list(p.Skills)}
	return WriteJSON(filepath.Join(root, ProjectFile), out)
}

// list makes a nil slice encode as [] rather than null.
func list(s []string) []string { return append([]string{}, s...) }

// FindProject returns the folder a project command applies to: the nearest one
// with a .skilllab.json, else the git root, else cwd. It never looks above the
// git root or at the home folder, whose agent folders are the global ones.
func FindProject(cwd, home string) (string, error) {
	cwd, home = resolve(cwd), resolve(home)
	for dir := cwd; dir != home; {
		if exists(filepath.Join(dir, ProjectFile)) || exists(filepath.Join(dir, ".git")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if cwd == home {
		return "", errors.New("your home folder is not a project; go into a project, or use --global")
	}
	return cwd, nil
}

func resolve(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// ReadJSON decodes path into v. In strict mode unknown fields are errors, which
// catches typos in hand-edited files.
func ReadJSON(path string, v any, strict bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		if strings.Contains(err.Error(), "unknown field") {
			return fmt.Errorf("%s: %w; check its spelling, or if a newer skl wrote this file, run: brew upgrade skl", path, err)
		}
		return fmt.Errorf("%s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("%s: unexpected content after the JSON object", path)
	}
	return nil
}

// WriteJSON replaces path in one step, so a crash can't leave half a file.
func WriteJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skilllab-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(buf.Bytes())
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

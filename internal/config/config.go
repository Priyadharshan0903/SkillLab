package config

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

const ProjectFile = ".skilllab.json"

type Source struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type Machine struct {
	Sources []Source `json:"sources"`
	Agents  []string `json:"agents"`
	Skills  []string `json:"skills"`
	// Launchers is left out when off, so an older skl can still read the file.
	Launchers bool `json:"launchers,omitempty"`
}

type Project struct {
	Sources []string `json:"sources"`
	Agents  []string `json:"agents"`
	Skills  []string `json:"skills"`
}

func LoadMachine(home string, defaultAgents []string) (*Machine, error) {
	machine := &Machine{}
	err := fileio.ReadStrictJSON(machinePath(home), machine)
	if errors.Is(err, fs.ErrNotExist) {
		machine.Agents = defaultAgents
		return machine, nil
	}
	return machine, err
}

func (m *Machine) Save(home string) error {
	return fileio.WriteJSON(machinePath(home), Machine{
		Sources:   emptyIfNil(m.Sources),
		Agents:    emptyIfNil(m.Agents),
		Skills:    emptyIfNil(m.Skills),
		Launchers: m.Launchers,
	})
}

func LoadProject(root string, defaultAgents []string) (project *Project, exists bool, err error) {
	project = &Project{}
	err = fileio.ReadStrictJSON(filepath.Join(root, ProjectFile), project)
	if errors.Is(err, fs.ErrNotExist) {
		project.Agents = defaultAgents
		return project, false, nil
	}
	return project, true, err
}

func (p *Project) Save(root string) error {
	return fileio.WriteJSON(filepath.Join(root, ProjectFile), Project{
		Sources: emptyIfNil(p.Sources),
		Agents:  emptyIfNil(p.Agents),
		Skills:  emptyIfNil(p.Skills),
	})
}

func LoadKnownProjects(home string) ([]string, error) {
	var roots []string
	err := fileio.ReadStrictJSON(knownProjectsPath(home), &roots)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return roots, err
}

func SaveKnownProjects(home string, roots []string) error {
	return fileio.WriteJSON(knownProjectsPath(home), roots)
}

func FindProject(cwd, home string) (string, error) {
	cwd, home = resolveLinks(cwd), resolveLinks(home)
	if cwd == home {
		return "", errors.New("your home folder is not a project; go into a project, or use --global")
	}
	for dir := cwd; dir != home; dir = filepath.Dir(dir) {
		if fileio.Exists(filepath.Join(dir, ProjectFile)) || fileio.Exists(filepath.Join(dir, ".git")) {
			return dir, nil
		}
		if isFilesystemRoot := dir == filepath.Dir(dir); isFilesystemRoot {
			break
		}
	}
	return cwd, nil
}

func machinePath(home string) string {
	return filepath.Join(home, ".skilllab", "config.json")
}

func knownProjectsPath(home string) string {
	return filepath.Join(home, ".skilllab", "projects.json")
}

func resolveLinks(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func emptyIfNil[T any](list []T) []T {
	return append([]T{}, list...)
}

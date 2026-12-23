package index

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

const (
	FileName = "index.json"

	currentVersion = 1
)

type Index struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	Skills      []Entry   `json:"skills"`
}

type Entry struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Triggers    []string `json:"triggers,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
	Agents      []string `json:"agents"`
	Path        string   `json:"path"`
	Hash        string   `json:"hash"`
	Source      string   `json:"-"`
	Text        string   `json:"-"`
}

func Build(repo string, knownAgents []string) (*Index, error) {
	folders, err := os.ReadDir(filepath.Join(repo, "skills"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s has no skills/ folder", repo)
	}
	if err != nil {
		return nil, err
	}
	built := &Index{Version: currentVersion, GeneratedAt: time.Now().UTC().Truncate(time.Second), Skills: []Entry{}}
	var problems []error
	for _, folder := range folders {
		if !folder.IsDir() || strings.HasPrefix(folder.Name(), ".") {
			continue
		}
		entry, err := buildEntry(filepath.Join(repo, "skills", folder.Name()), knownAgents)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		built.Skills = append(built.Skills, entry)
	}
	return built, errors.Join(problems...)
}

// CheckSkill reports what would stop the skill in dir from being indexed.
func CheckSkill(dir string, knownAgents []string) error {
	_, err := buildEntry(dir, knownAgents)
	return err
}

func buildEntry(dir string, knownAgents []string) (Entry, error) {
	loaded, err := skill.Load(dir)
	if err != nil {
		return Entry{}, err
	}
	for _, agent := range loaded.Agents {
		if !slices.Contains(knownAgents, agent) {
			return Entry{}, fmt.Errorf("%s: unknown agent %q (known: %s)", loaded.Name, agent, strings.Join(knownAgents, ", "))
		}
	}
	hash, err := skill.Hash(dir)
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{Path: "skills/" + loaded.Name, Hash: hash}
	entry.Describe(loaded, knownAgents)
	return entry, nil
}

func (e *Entry) Describe(described *skill.Skill, knownAgents []string) {
	e.Name = described.Name
	e.Description = described.Description
	e.Tags = append([]string{}, described.Tags...)
	e.Triggers = described.Triggers
	e.Keywords = described.Keywords
	e.Agents = described.Agents
	if len(e.Agents) == 0 {
		e.Agents = knownAgents
	}
}

func Load(repo string, knownAgents []string) (*Index, error) {
	path := filepath.Join(repo, FileName)
	var loaded Index
	err := fileio.ReadJSON(path, &loaded)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(repo, "skills")); errors.Is(err, fs.ErrNotExist) {
			return &Index{Version: currentVersion, Skills: []Entry{}}, nil
		}
		return Build(repo, knownAgents)
	}
	if err != nil {
		return nil, err
	}
	if loaded.Version != currentVersion {
		return nil, fmt.Errorf("%s has version %d, but this skl reads version %d; run: brew upgrade skl", path, loaded.Version, currentVersion)
	}
	return &loaded, nil
}

func Save(repo string, updated *Index) (changed bool, err error) {
	path := filepath.Join(repo, FileName)
	var saved Index
	if err := fileio.ReadJSON(path, &saved); err == nil && saved.Version == updated.Version && reflect.DeepEqual(saved.Skills, updated.Skills) {
		return false, nil
	}
	return true, fileio.WriteJSON(path, updated)
}

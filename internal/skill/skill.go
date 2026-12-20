// Package skill reads skill folders: a SKILL.md with YAML frontmatter plus any
// supporting files.
package skill

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// FileName is the file every skill folder must contain.
	FileName = "SKILL.md"
	// MarkerFile is written into each installed copy. Folders without it were
	// not installed by skl and are never changed.
	MarkerFile = ".skilllab-managed"
)

// Skill is the metadata of one skill folder.
type Skill struct {
	Name        string
	Description string
	Tags        []string
	Triggers    []string
	// Agents limits the skill to some agents. Empty means every agent.
	Agents []string
	Dir    string
}

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidateName rejects anything that isn't a plain kebab-case name. Names become
// folder names, so this also keeps paths like "../x" out.
func ValidateName(name string) error {
	if len(name) > 64 || !nameRE.MatchString(name) {
		return fmt.Errorf("invalid skill name %q: use lowercase letters, digits and single hyphens, 64 characters at most", name)
	}
	return nil
}

// stringList accepts a YAML list or a comma-separated string.
type stringList []string

func (l *stringList) UnmarshalYAML(n *yaml.Node) error {
	var items []string
	if n.Kind == yaml.ScalarNode {
		items = strings.Split(n.Value, ",")
	} else if err := n.Decode(&items); err != nil {
		return err
	}
	for _, s := range items {
		if s = strings.TrimSpace(s); s != "" {
			*l = append(*l, s)
		}
	}
	return nil
}

type frontmatter struct {
	Name        string     `yaml:"name"`
	Description string     `yaml:"description"`
	Tags        stringList `yaml:"tags"`
	Triggers    stringList `yaml:"triggers"`
	Agents      stringList `yaml:"agents"`
	// Some skill hosts reject unknown top-level fields, so tags, triggers and agents may
	// live under metadata instead.
	Metadata struct {
		Tags     stringList `yaml:"tags"`
		Triggers stringList `yaml:"triggers"`
		Agents   stringList `yaml:"agents"`
	} `yaml:"metadata"`
}

// Load reads and validates the skill in dir, whose folder must be named after it.
func Load(dir string) (*Skill, error) {
	s, err := Read(dir)
	if err != nil {
		return nil, err
	}
	if base := filepath.Base(dir); s.Name != base {
		return nil, fmt.Errorf("%s: name %q must match its folder name %q", filepath.Join(dir, FileName), s.Name, base)
	}
	return s, nil
}

// Read is Load for a folder that may have any name.
func Read(dir string) (*Skill, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return nil, err
	}
	return ParseFile(dir, data)
}

// ParseFile parses an already-read SKILL.md and attaches its source directory.
func ParseFile(dir string, data []byte) (*Skill, error) {
	s, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, FileName), err)
	}
	s.Dir = dir
	return s, nil
}

func parse(data []byte) (*Skill, error) {
	block, err := frontmatterBlock(data)
	if err != nil {
		return nil, err
	}
	var fm frontmatter
	if err := yaml.Unmarshal(block, &fm); err != nil {
		return nil, fmt.Errorf("frontmatter is not valid YAML (put quotes around values that contain \": \"): %w", err)
	}
	if err := ValidateName(fm.Name); err != nil {
		return nil, err
	}
	s := &Skill{
		Name:        fm.Name,
		Description: strings.Join(strings.Fields(fm.Description), " "),
		Tags:        append(fm.Tags, fm.Metadata.Tags...),
		Triggers:    append(fm.Triggers, fm.Metadata.Triggers...),
		Agents:      append(fm.Agents, fm.Metadata.Agents...),
	}
	if s.Description == "" {
		return nil, errors.New("description is empty; agents use it to decide when to load the skill")
	}
	return s, nil
}

func frontmatterBlock(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	lines := strings.Split(string(data), "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return nil, errors.New("missing frontmatter: the first line must be ---")
	}
	for i, line := range lines[1:] {
		if strings.TrimRight(line, " \t") == "---" {
			return []byte(strings.Join(lines[1:i+1], "\n")), nil
		}
	}
	return nil, errors.New("frontmatter is never closed with ---")
}

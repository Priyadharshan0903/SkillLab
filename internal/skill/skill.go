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
	FileName   = "SKILL.md"
	MarkerFile = ".skilllab-managed"

	maxNameLength = 64
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Skill struct {
	Name        string
	Description string
	Tags        []string
	Triggers    []string
	Keywords    []string
	Agents      []string
	Text        string
}

type labels struct {
	Tags     stringList `yaml:"tags"`
	Triggers stringList `yaml:"triggers"`
	Keywords stringList `yaml:"keywords"`
	Agents   stringList `yaml:"agents"`
}

type frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	labels      `yaml:",inline"`
	Metadata    labels `yaml:"metadata"`
}

type stringList []string

func (l *stringList) UnmarshalYAML(node *yaml.Node) error {
	var items []string
	if node.Kind == yaml.ScalarNode {
		items = strings.Split(node.Value, ",")
	} else if err := node.Decode(&items); err != nil {
		return err
	}
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			*l = append(*l, item)
		}
	}
	return nil
}

func ValidateName(name string) error {
	if len(name) > maxNameLength || !namePattern.MatchString(name) {
		return fmt.Errorf("invalid skill name %q: use lowercase letters, digits and single hyphens, 64 characters at most", name)
	}
	return nil
}

func Load(dir string) (*Skill, error) {
	loaded, err := LoadFromAnyFolder(dir)
	if err != nil {
		return nil, err
	}
	if folder := filepath.Base(dir); loaded.Name != folder {
		return nil, fmt.Errorf("%s: name %q must match its folder name %q", filepath.Join(dir, FileName), loaded.Name, folder)
	}
	return loaded, nil
}

func LoadFromAnyFolder(dir string) (*Skill, error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return parsed, nil
}

func parse(data []byte) (*Skill, error) {
	block, err := frontmatterBlock(data)
	if err != nil {
		return nil, err
	}
	var fields frontmatter
	if err := yaml.Unmarshal(block, &fields); err != nil {
		return nil, fmt.Errorf("frontmatter is not valid YAML (put quotes around values that contain \": \"): %w", err)
	}
	if err := ValidateName(fields.Name); err != nil {
		return nil, err
	}
	description := strings.Join(strings.Fields(fields.Description), " ")
	if description == "" {
		return nil, errors.New("description is empty; agents use it to decide when to load the skill")
	}
	return &Skill{
		Name:        fields.Name,
		Description: description,
		Tags:        append(fields.Tags, fields.Metadata.Tags...),
		Triggers:    append(fields.Triggers, fields.Metadata.Triggers...),
		Keywords:    append(fields.Keywords, fields.Metadata.Keywords...),
		Agents:      append(fields.Agents, fields.Metadata.Agents...),
		Text:        string(data),
	}, nil
}

func frontmatterBlock(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	lines := strings.Split(string(data), "\n")
	if !isFence(lines[0]) {
		return nil, errors.New("missing frontmatter: the first line must be ---")
	}
	for i, line := range lines[1:] {
		if isFence(line) {
			return []byte(strings.Join(lines[1:i+1], "\n")), nil
		}
	}
	return nil, errors.New("frontmatter is never closed with ---")
}

func isFence(line string) bool {
	return strings.TrimRight(line, " \t") == "---"
}

package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SetDescription changes only a single-line description. Round-tripping the
// entire YAML document would also reformat the author's other fields.
func SetDescription(dir, description string) error {
	path := filepath.Join(dir, FileName)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular SKILL.md")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	block, err := frontmatterBlock(data)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil {
		return err
	}
	unsupported := errors.New("use a single-line description in skilllab/SKILL.md before generating the catalogue")
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return unsupported
	}
	fields := doc.Content[0].Content
	lines := bytes.Split(data, []byte("\n"))
	var next []byte
	for i := 0; i < len(fields); i += 2 {
		if fields[i].Value != "description" {
			continue
		}
		value := fields[i+1]
		if fields[i].Line != value.Line || value.Kind != yaml.ScalarNode || value.Anchor != "" || value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			return unsupported
		}
		line := string(lines[value.Line])
		if !strings.HasPrefix(line, "description:") {
			return unsupported
		}
		encoded, err := json.Marshal(description)
		if err != nil {
			return err
		}
		replacement := "description: " + string(encoded)
		if value.LineComment != "" {
			replacement += " " + value.LineComment
		}
		if strings.HasSuffix(line, "\r") {
			replacement += "\r"
		}
		lines[value.Line] = []byte(replacement)
		next = bytes.Join(lines, []byte("\n"))
		break
	}
	check, err := parse(next)
	if err != nil || check.Description != description {
		return unsupported
	}
	tmp, err := os.CreateTemp(dir, ".skilllab-description-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(next)
	if err = errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

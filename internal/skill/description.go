package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

const descriptionKey = "description:"

var errMultilineDescription = errors.New("use a single-line description in skilllab/SKILL.md before generating the catalogue")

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
	updated, err := replaceDescription(data, description)
	if err != nil {
		return err
	}
	return fileio.WriteAtomic(path, updated, info.Mode().Perm())
}

func replaceDescription(data []byte, description string) ([]byte, error) {
	block, err := frontmatterBlock(data)
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(block, &document); err != nil {
		return nil, err
	}
	current := singleLineDescription(&document)
	if current == nil {
		return nil, errMultilineDescription
	}
	lines := bytes.Split(data, []byte("\n"))
	oldLine := string(lines[current.Line])
	if !strings.HasPrefix(oldLine, descriptionKey) {
		return nil, errMultilineDescription
	}
	quoted, err := json.Marshal(description)
	if err != nil {
		return nil, err
	}
	newLine := descriptionKey + " " + string(quoted)
	if current.LineComment != "" {
		newLine += " " + current.LineComment
	}
	if strings.HasSuffix(oldLine, "\r") {
		newLine += "\r"
	}
	lines[current.Line] = []byte(newLine)
	updated := bytes.Join(lines, []byte("\n"))

	if reparsed, err := parse(updated); err != nil || reparsed.Description != description {
		return nil, errMultilineDescription
	}
	return updated, nil
}

func singleLineDescription(document *yaml.Node) *yaml.Node {
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	fields := document.Content[0].Content
	for i := 0; i < len(fields); i += 2 {
		key, value := fields[i], fields[i+1]
		if key.Value != "description" {
			continue
		}
		isBlock := value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
		if key.Line != value.Line || value.Kind != yaml.ScalarNode || value.Anchor != "" || isBlock {
			return nil
		}
		return value
	}
	return nil
}

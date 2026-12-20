// Package agentcfg edits the files an agent reads when a session starts: its
// instructions file and its hook settings. Every edit keeps the user's own content.
package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	blockBegin = "<!-- skl:begin"
	blockEnd   = "<!-- skl:end -->"

	// HookMarker is in the command of every hook skl adds, so a later run finds it.
	HookMarker = ".skilllab/hooks/session.sh"
)

// SetBlock returns text with the skl block set to block, and whether that changed
// anything. An existing block is replaced in place; otherwise block goes at the
// end. Text outside the markers is never touched.
func SetBlock(text, block string) (string, bool, error) {
	block = strings.TrimSpace(block)
	if !strings.HasPrefix(block, blockBegin) || !strings.HasSuffix(block, blockEnd) {
		return text, false, errors.New("the skl block must start and end with its markers")
	}
	start := strings.Index(text, blockBegin)
	if start < 0 {
		if strings.Contains(text, blockEnd) {
			return text, false, errors.New("found an skl end marker with no start; fix or delete it by hand")
		}
		out := strings.TrimRight(text, "\n")
		if out != "" {
			out += "\n\n"
		}
		out += block + "\n"
		return out, true, nil
	}
	end := strings.Index(text[start:], blockEnd)
	if end < 0 {
		return text, false, errors.New("found an skl start marker with no end; fix or delete it by hand")
	}
	out := text[:start] + block + text[start+end+len(blockEnd):]
	return out, out != text, nil
}

// SetSessionHook makes a Claude Code settings file run command when a session
// starts. data may be empty. A hook added earlier (one whose command contains
// HookMarker) is updated, not repeated. Everything else in the file is kept, but
// keys come back sorted and the file is re-indented.
func SetSessionHook(data []byte, command string) ([]byte, bool, error) {
	settings := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber() // keep numbers as written
		if err := dec.Decode(&settings); err != nil {
			return nil, false, fmt.Errorf("settings.json is not plain JSON, so skl left it alone: %w", err)
		}
	}
	before, err := encode(settings)
	if err != nil {
		return nil, false, err
	}

	hooks, err := object(settings, "hooks")
	if err != nil {
		return nil, false, err
	}
	groups, err := array(hooks, "SessionStart")
	if err != nil {
		return nil, false, err
	}
	found := false
	for _, g := range groups {
		group, _ := g.(map[string]any)
		list, _ := group["hooks"].([]any)
		for _, h := range list {
			if hook, _ := h.(map[string]any); hook != nil {
				if cmd, _ := hook["command"].(string); strings.Contains(cmd, HookMarker) {
					hook["command"], found = command, true
				}
			}
		}
	}
	if !found {
		groups = append(groups, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}})
	}
	hooks["SessionStart"] = groups
	settings["hooks"] = hooks

	out, err := encode(settings)
	if err != nil {
		return nil, false, err
	}
	return out, len(bytes.TrimSpace(data)) == 0 || !bytes.Equal(before, out), nil
}

func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func object(m map[string]any, key string) (map[string]any, error) {
	switch v := m[key].(type) {
	case nil:
		return map[string]any{}, nil
	case map[string]any:
		return v, nil
	}
	return nil, fmt.Errorf("%q in settings.json is not an object, so skl left it alone", key)
}

func array(m map[string]any, key string) ([]any, error) {
	switch v := m[key].(type) {
	case nil:
		return nil, nil
	case []any:
		return v, nil
	}
	return nil, fmt.Errorf("%q in settings.json is not a list, so skl left it alone", key)
}

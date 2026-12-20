// Package agentcfg edits the files an agent reads when a session starts: its
// instructions file and its hook settings. Every edit keeps the user's own content.
package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	blockBegin = "<!-- skl:begin"
	blockEnd   = "<!-- skl:end -->"

	// HookMarker is in the command of every hook skl adds, so a later run finds it.
	HookMarker = "skl hook session"

	// HookCommand is what Claude Code runs. It is quiet when skl isn't installed.
	HookCommand = "command -v skl >/dev/null 2>&1 && skl hook session || true"
)

// SetBlock returns text with the skl block set to block, and whether that changed
// anything. An existing block is replaced in place; otherwise block goes at the
// end. Text outside the markers is never touched.
func SetBlock(text, block string) (string, bool, error) {
	block = strings.TrimSpace(block)
	if !strings.HasPrefix(block, blockBegin) || !strings.HasSuffix(block, blockEnd) {
		return text, false, errors.New("the skl block must start and end with its markers")
	}
	start, end, err := findBlock(text)
	if err != nil {
		return text, false, err
	}
	if start < 0 {
		out := strings.TrimRight(text, "\n")
		if out != "" {
			out += "\n\n"
		}
		out += block + "\n"
		return out, true, nil
	}
	out := text[:start] + block + text[end:]
	return out, out != text, nil
}

// RemoveBlock returns text without the skl block, and whether there was one.
func RemoveBlock(text string) (string, bool, error) {
	start, end, err := findBlock(text)
	if err != nil || start < 0 {
		return text, false, err
	}
	before, after := strings.TrimRight(text[:start], "\n"), strings.TrimLeft(text[end:], "\n")
	switch {
	case before == "":
		return after, true, nil
	case after == "":
		return before + "\n", true, nil
	}
	return before + "\n\n" + after, true, nil
}

// HasBlock reports whether text holds the skl block.
func HasBlock(text string) bool {
	start, _, err := findBlock(text)
	return err == nil && start >= 0
}

// findBlock returns where the block starts and ends, or -1 if there is none.
func findBlock(text string) (start, end int, err error) {
	start = strings.Index(text, blockBegin)
	if start < 0 {
		if strings.Contains(text, blockEnd) {
			return -1, -1, errors.New("found an skl end marker with no start; fix or delete it by hand")
		}
		return -1, -1, nil
	}
	n := strings.Index(text[start:], blockEnd)
	if n < 0 {
		return -1, -1, errors.New("found an skl start marker with no end; fix or delete it by hand")
	}
	return start, start + n + len(blockEnd), nil
}

// SetSessionHook makes a Claude Code settings file run command when a session
// starts. data may be empty. A hook added earlier (one whose command contains
// HookMarker) is updated, not repeated. Everything else in the file is kept, but
// keys come back sorted and the file is re-indented.
func SetSessionHook(data []byte, command string) ([]byte, bool, error) {
	settings, err := decode(data)
	if err != nil {
		return nil, false, err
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
	for _, hook := range ownHooks(groups) {
		hook["command"], found = command, true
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

// RemoveSessionHook takes skl's hook out of a settings file, and drops any list
// or group that this leaves empty. Other hooks are kept.
func RemoveSessionHook(data []byte) ([]byte, bool, error) {
	settings, err := decode(data)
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
	var kept []any
	removed := false
	for _, g := range groups {
		group, _ := g.(map[string]any)
		list, _ := group["hooks"].([]any)
		var keep []any
		for _, h := range list {
			if hook, _ := h.(map[string]any); hook != nil && isOurs(hook) {
				removed = true
				continue
			}
			keep = append(keep, h)
		}
		if len(list) > 0 {
			if len(keep) == 0 {
				continue // the group held only our hook
			}
			group["hooks"] = keep
		}
		kept = append(kept, g)
	}
	if !removed {
		return data, false, nil
	}
	if len(kept) == 0 {
		delete(hooks, "SessionStart")
	} else {
		hooks["SessionStart"] = kept
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	} else {
		settings["hooks"] = hooks
	}
	out, err := encode(settings)
	return out, true, err
}

// HasHook reports whether a settings file runs skl's hook at session start.
func HasHook(data []byte) bool {
	settings, err := decode(data)
	if err != nil {
		return false
	}
	hooks, err := object(settings, "hooks")
	if err != nil {
		return false
	}
	groups, err := array(hooks, "SessionStart")
	return err == nil && len(ownHooks(groups)) > 0
}

// ownHooks returns the hooks in groups that skl added.
func ownHooks(groups []any) []map[string]any {
	var out []map[string]any
	for _, g := range groups {
		group, _ := g.(map[string]any)
		list, _ := group["hooks"].([]any)
		for _, h := range list {
			if hook, _ := h.(map[string]any); hook != nil && isOurs(hook) {
				out = append(out, hook)
			}
		}
	}
	return out
}

func isOurs(hook map[string]any) bool {
	cmd, _ := hook["command"].(string)
	return strings.Contains(cmd, HookMarker)
}

func decode(data []byte) (map[string]any, error) {
	settings := map[string]any{}
	if len(bytes.TrimSpace(data)) == 0 {
		return settings, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // keep numbers as written
	if err := dec.Decode(&settings); err != nil {
		return nil, fmt.Errorf("settings.json is not plain JSON, so skl left it alone: %w", err)
	}
	if settings == nil {
		return nil, errors.New("settings.json holds null rather than an object, so skl left it alone")
	}
	// Anything after the object, such as a comment or a second object, would be lost.
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("settings.json has more than one JSON value, or text after it, so skl left it alone")
	}
	return settings, nil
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

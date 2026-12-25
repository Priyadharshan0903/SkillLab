package agentcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

const (
	hookSignature       = "skl hook session"
	promptHookSignature = "skl hook prompt"
)

type HookFile struct {
	name         string
	event        string
	command      string
	cursorFormat bool
	// topLevel means the events sit at the top of the file, with no "hooks"
	// object around them, as in Factory Droid's hooks.json.
	topLevel bool
	// signature finds skl's own hook among the user's. Empty means the
	// session hook's.
	signature string
}

var (
	ClaudeSettings = HookFile{name: "settings.json", event: "SessionStart", command: quietCommand(hookSignature)}
	CodexHooks     = HookFile{name: "hooks.json", event: "SessionStart", command: quietCommand(hookSignature + " --agent codex")}
	CursorHooks    = HookFile{name: "hooks.json", event: "sessionStart", command: quietCommand(hookSignature + " --agent cursor"), cursorFormat: true}
	// QwenSettings uses the same hooks layout as Claude Code's settings.json.
	QwenSettings = HookFile{name: "settings.json", event: "SessionStart", command: quietCommand(hookSignature + " --agent qwen")}
	// DroidHooks is Factory Droid's hooks.json, which lists events at the top
	// level. Droid prefers it to settings.json for the same event.
	DroidHooks = HookFile{name: "hooks.json", event: "SessionStart", command: quietCommand(hookSignature + " --agent droid"), topLevel: true}
	// CodexPromptHooks runs skl hook prompt when the user submits a prompt in
	// Codex. It is opt-in and separate from the session hook.
	CodexPromptHooks = HookFile{name: "hooks.json", event: "UserPromptSubmit", command: quietCommand(promptHookSignature + " --agent codex"), signature: promptHookSignature}
)

func (f HookFile) isSklHook(hook any) bool {
	signature := f.signature
	if signature == "" {
		signature = hookSignature
	}
	fields, _ := hook.(jsonObject)
	command, _ := fields["command"].(string)
	return strings.Contains(command, signature)
}

type jsonObject = map[string]any

func quietCommand(command string) string {
	return "command -v skl >/dev/null 2>&1 && " + command + " || true"
}

func (f HookFile) SetSessionHook(data []byte) ([]byte, error) {
	settings, hooks, groups, err := f.readSessionHooks(data)
	if err != nil {
		return nil, err
	}
	sklHooks := f.findSklHooks(groups)
	for _, hook := range sklHooks {
		hook["command"] = f.command
	}
	if len(sklHooks) == 0 {
		groups = append(groups, f.newEntry())
	}
	if f.cursorFormat && settings["version"] == nil {
		settings["version"] = 1
	}
	hooks[f.event] = groups
	if !f.topLevel {
		settings["hooks"] = hooks
	}
	return fileio.EncodeJSON(settings)
}

func (f HookFile) newEntry() jsonObject {
	if f.cursorFormat {
		return jsonObject{"command": f.command}
	}
	return jsonObject{"hooks": []any{jsonObject{"type": "command", "command": f.command}}}
}

func (f HookFile) RemoveSessionHook(data []byte) ([]byte, error) {
	settings, hooks, groups, err := f.readSessionHooks(data)
	if err != nil {
		return nil, err
	}
	if len(f.findSklHooks(groups)) == 0 {
		return data, nil
	}
	if remaining := f.withoutSklHooks(groups); len(remaining) > 0 {
		hooks[f.event] = remaining
	} else {
		delete(hooks, f.event)
	}
	if len(hooks) == 0 && !f.cursorFormat && !f.topLevel {
		delete(settings, "hooks")
	}
	return fileio.EncodeJSON(settings)
}

func (f HookFile) HasSessionHook(data []byte) bool {
	_, _, groups, err := f.readSessionHooks(data)
	return err == nil && len(f.findSklHooks(groups)) > 0
}

func (f HookFile) readSessionHooks(data []byte) (settings, hooks jsonObject, groups []any, err error) {
	if settings, err = f.decode(data); err != nil {
		return nil, nil, nil, err
	}
	hooks = settings
	if !f.topLevel {
		if hooks, err = f.objectField(settings, "hooks"); err != nil {
			return nil, nil, nil, err
		}
	}
	if groups, err = f.listField(hooks, f.event); err != nil {
		return nil, nil, nil, err
	}
	return settings, hooks, groups, nil
}

func (f HookFile) findSklHooks(groups []any) []jsonObject {
	var found []jsonObject
	for _, group := range groups {
		for _, hook := range append(hooksInGroup(group), group) {
			if f.isSklHook(hook) {
				found = append(found, hook.(jsonObject))
			}
		}
	}
	return found
}

func (f HookFile) withoutSklHooks(groups []any) []any {
	var keptGroups []any
	for _, group := range groups {
		if f.isSklHook(group) {
			continue
		}
		if hooks := hooksInGroup(group); slices.ContainsFunc(hooks, f.isSklHook) {
			hooks = slices.DeleteFunc(hooks, f.isSklHook)
			if len(hooks) == 0 {
				continue
			}
			group.(jsonObject)["hooks"] = hooks
		}
		keptGroups = append(keptGroups, group)
	}
	return keptGroups
}

func hooksInGroup(group any) []any {
	fields, _ := group.(jsonObject)
	hooks, _ := fields["hooks"].([]any)
	return hooks
}

func (f HookFile) decode(data []byte) (jsonObject, error) {
	settings := jsonObject{}
	if len(bytes.TrimSpace(data)) == 0 {
		return settings, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&settings); err != nil {
		return nil, fmt.Errorf("%s is not plain JSON, so skl left it alone: %w", f.name, err)
	}
	if settings == nil {
		return nil, fmt.Errorf("%s holds null rather than an object, so skl left it alone", f.name)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s has more than one JSON value, or text after it, so skl left it alone", f.name)
	}
	return settings, nil
}

func (f HookFile) objectField(object jsonObject, key string) (jsonObject, error) {
	switch value := object[key].(type) {
	case nil:
		return jsonObject{}, nil
	case jsonObject:
		return value, nil
	}
	return nil, fmt.Errorf("%q in %s is not an object, so skl left it alone", key, f.name)
}

func (f HookFile) listField(object jsonObject, key string) ([]any, error) {
	switch value := object[key].(type) {
	case nil:
		return nil, nil
	case []any:
		return value, nil
	}
	return nil, fmt.Errorf("%q in %s is not a list, so skl left it alone", key, f.name)
}

func IsEmpty(content []byte) bool {
	compact := strings.Join(strings.Fields(string(content)), "")
	return slices.Contains([]string{"", "{}", `{"hooks":{},"version":1}`}, compact)
}

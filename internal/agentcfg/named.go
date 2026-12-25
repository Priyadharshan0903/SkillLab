package agentcfg

import (
	"fmt"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

// NamedHookFile is a hooks.json that keys each hook by its own name, with the
// events inside it, as in Antigravity:
//
//	{"skilllab": {"SessionStart": [{"type": "command", "command": "..."}]}}
//
// skl owns only the entry with its name.
type NamedHookFile struct {
	name     string
	hookName string
	event    string
	command  string
}

// AntigravityHooks is Antigravity's global ~/.gemini/config/hooks.json, read by
// the Antigravity app, CLI and IDE.
var AntigravityHooks = NamedHookFile{name: "hooks.json", hookName: "skilllab", event: "SessionStart", command: quietCommand(hookSignature + " --agent antigravity")}

func (f NamedHookFile) json() HookFile {
	return HookFile{name: f.name}
}

func (f NamedHookFile) read(data []byte) (settings, entry jsonObject, err error) {
	if settings, err = f.json().decode(data); err != nil {
		return nil, nil, err
	}
	switch value := settings[f.hookName].(type) {
	case nil:
		return settings, nil, nil
	case jsonObject:
		if _, err := f.json().listField(value, f.event); err != nil {
			return nil, nil, err
		}
		if !f.isOurs(value) {
			return nil, nil, fmt.Errorf("%s already has a hook named %q that skl didn't add, so skl left it alone", f.name, f.hookName)
		}
		return settings, value, nil
	}
	return nil, nil, fmt.Errorf("%q in %s is not an object, so skl left it alone", f.hookName, f.name)
}

func (f NamedHookFile) isOurs(entry jsonObject) bool {
	handlers, _ := entry[f.event].([]any)
	for _, handler := range handlers {
		if f.json().isSklHook(handler) {
			return true
		}
	}
	return false
}

func (f NamedHookFile) SetSessionHook(data []byte) ([]byte, error) {
	settings, entry, err := f.read(data)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		entry = jsonObject{}
	}
	// Keep any other keys the user added to skl's entry, such as "enabled".
	entry[f.event] = []any{jsonObject{"type": "command", "command": f.command}}
	settings[f.hookName] = entry
	return fileio.EncodeJSON(settings)
}

func (f NamedHookFile) RemoveSessionHook(data []byte) ([]byte, error) {
	settings, entry, err := f.read(data)
	if err != nil || entry == nil {
		return data, err
	}
	delete(settings, f.hookName)
	return fileio.EncodeJSON(settings)
}

func (f NamedHookFile) HasSessionHook(data []byte) bool {
	_, entry, err := f.read(data)
	return err == nil && entry != nil
}

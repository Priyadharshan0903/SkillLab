package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

const (
	hookSignature = "skl hook session"
	hookCommand   = "command -v skl >/dev/null 2>&1 && " + hookSignature + " || true"

	sessionEvent = "SessionStart"
)

type jsonObject = map[string]any

func SetSessionHook(data []byte) ([]byte, error) {
	settings, hooks, groups, err := readSessionHooks(data)
	if err != nil {
		return nil, err
	}
	sklHooks := findSklHooks(groups)
	for _, hook := range sklHooks {
		hook["command"] = hookCommand
	}
	if len(sklHooks) == 0 {
		groups = append(groups, jsonObject{"hooks": []any{jsonObject{"type": "command", "command": hookCommand}}})
	}
	hooks[sessionEvent] = groups
	settings["hooks"] = hooks
	return fileio.EncodeJSON(settings)
}

func RemoveSessionHook(data []byte) ([]byte, error) {
	settings, hooks, groups, err := readSessionHooks(data)
	if err != nil {
		return nil, err
	}
	if len(findSklHooks(groups)) == 0 {
		return data, nil
	}
	if remaining := withoutSklHooks(groups); len(remaining) > 0 {
		hooks[sessionEvent] = remaining
	} else {
		delete(hooks, sessionEvent)
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	}
	return fileio.EncodeJSON(settings)
}

func HasHook(data []byte) bool {
	_, _, groups, err := readSessionHooks(data)
	return err == nil && len(findSklHooks(groups)) > 0
}

func readSessionHooks(data []byte) (settings, hooks jsonObject, groups []any, err error) {
	if settings, err = decodeSettings(data); err != nil {
		return nil, nil, nil, err
	}
	if hooks, err = objectField(settings, "hooks"); err != nil {
		return nil, nil, nil, err
	}
	if groups, err = listField(hooks, sessionEvent); err != nil {
		return nil, nil, nil, err
	}
	return settings, hooks, groups, nil
}

func findSklHooks(groups []any) []jsonObject {
	var found []jsonObject
	for _, group := range groups {
		for _, hook := range hooksInGroup(group) {
			if isSklHook(hook) {
				found = append(found, hook.(jsonObject))
			}
		}
	}
	return found
}

func withoutSklHooks(groups []any) []any {
	var keptGroups []any
	for _, group := range groups {
		if hooks := hooksInGroup(group); slices.ContainsFunc(hooks, isSklHook) {
			hooks = slices.DeleteFunc(hooks, isSklHook)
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

func isSklHook(hook any) bool {
	fields, _ := hook.(jsonObject)
	command, _ := fields["command"].(string)
	return strings.Contains(command, hookSignature)
}

func decodeSettings(data []byte) (jsonObject, error) {
	settings := jsonObject{}
	if len(bytes.TrimSpace(data)) == 0 {
		return settings, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&settings); err != nil {
		return nil, fmt.Errorf("settings.json is not plain JSON, so skl left it alone: %w", err)
	}
	if settings == nil {
		return nil, errors.New("settings.json holds null rather than an object, so skl left it alone")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("settings.json has more than one JSON value, or text after it, so skl left it alone")
	}
	return settings, nil
}

func objectField(object jsonObject, key string) (jsonObject, error) {
	switch value := object[key].(type) {
	case nil:
		return jsonObject{}, nil
	case jsonObject:
		return value, nil
	}
	return nil, fmt.Errorf("%q in settings.json is not an object, so skl left it alone", key)
}

func listField(object jsonObject, key string) ([]any, error) {
	switch value := object[key].(type) {
	case nil:
		return nil, nil
	case []any:
		return value, nil
	}
	return nil, fmt.Errorf("%q in settings.json is not a list, so skl left it alone", key)
}

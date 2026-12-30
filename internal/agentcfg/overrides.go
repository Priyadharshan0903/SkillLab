package agentcfg

import (
	"slices"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

// MenuOnly is the skillOverrides value that keeps a skill in Claude Code's /
// menu but out of the list Claude sees, so it costs no context until called.
const MenuOnly = "user-invocable-only"

const overridesKey = "skillOverrides"

// SetSkillOverrides gives each name in add the MenuOnly value in Claude Code's
// settings.json, and takes out each name in remove that still holds MenuOnly.
// A name the user set to another value is left alone and not returned. It
// returns the new file and the names that now hold MenuOnly because of add.
func SetSkillOverrides(data []byte, add, remove []string) ([]byte, []string, error) {
	f := ClaudeSettings
	settings, err := f.decode(data)
	if err != nil {
		return nil, nil, err
	}
	overrides, err := f.objectField(settings, overridesKey)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range remove {
		if overrides[name] == MenuOnly && !slices.Contains(add, name) {
			delete(overrides, name)
		}
	}
	var owned []string
	for _, name := range add {
		switch value, set := overrides[name]; {
		case !set:
			overrides[name] = MenuOnly
			owned = append(owned, name)
		case value == MenuOnly:
			owned = append(owned, name)
		}
	}
	if len(overrides) == 0 {
		delete(settings, overridesKey)
	} else {
		settings[overridesKey] = overrides
	}
	if len(settings) == 0 && len(data) == 0 {
		return nil, owned, nil
	}
	out, err := fileio.EncodeJSON(settings)
	return out, owned, err
}

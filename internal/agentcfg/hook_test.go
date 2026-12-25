package agentcfg

import (
	"encoding/json"
	"strings"
	"testing"
)

var (
	sklHookJSON  = `{"type":"command","command":"` + ClaudeSettings.command + `"}`
	userHookJSON = `{"type":"command","command":"echo mine"}`
)

func TestSetSessionHookCreatesSettings(t *testing.T) {
	settings, err := ClaudeSettings.SetSessionHook(nil)
	if err != nil || !strings.Contains(string(settings), `"SessionStart"`) || !ClaudeSettings.HasSessionHook(settings) {
		t.Fatalf("hook missing: %s, %v", settings, err)
	}
	if again, err := ClaudeSettings.SetSessionHook(settings); err != nil || string(again) != string(settings) {
		t.Errorf("a second run must change nothing: %s, %v", again, err)
	}
}

func TestSetSessionHookKeepsOtherSettings(t *testing.T) {
	original := `{"model":"opus","big":12345678901234567890,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"rtk hook claude"}]}],"SessionStart":[{"hooks":[` + userHookJSON + `]}]}}`
	settings, err := ClaudeSettings.SetSessionHook([]byte(original))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"model": "opus"`, "rtk hook claude", "echo mine", "12345678901234567890", hookSignature} {
		if !strings.Contains(string(settings), want) {
			t.Errorf("lost %q:\n%s", want, settings)
		}
	}
}

func TestSetSessionHookReplacesAnOlderCommand(t *testing.T) {
	original := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/old/place/skl hook session"}]}]}}`
	settings, err := ClaudeSettings.SetSessionHook([]byte(original))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settings), "/old/place") || strings.Count(string(settings), hookSignature) != 1 {
		t.Errorf("should update the hook, not add a second one:\n%s", settings)
	}
}

func TestUnusableSettingsAreRefused(t *testing.T) {
	for _, original := range []string{
		`{"model": }`, "// comment\n{}", `{"hooks":[]}`, `{"hooks":{"SessionStart":{}}}`,
		"null", "{\"model\":\"opus\"}\n// keep me", `{"model":"opus"} {"x":1}`, `{"a":1}]`,
	} {
		if settings, err := ClaudeSettings.SetSessionHook([]byte(original)); err == nil || settings != nil {
			t.Errorf("SetSessionHook(%q) = %q, %v; want only an error", original, settings, err)
		}
		if settings, err := ClaudeSettings.RemoveSessionHook([]byte(original)); err == nil || settings != nil {
			t.Errorf("RemoveSessionHook(%q) = %q, %v; want only an error", original, settings, err)
		}
		if ClaudeSettings.HasSessionHook([]byte(original)) {
			t.Errorf("HasSessionHook(%q) should be false", original)
		}
	}
	if _, err := ClaudeSettings.SetSessionHook([]byte("{\"model\":\"opus\"}\n\n  \n")); err != nil {
		t.Errorf("trailing whitespace should be accepted: %v", err)
	}
}

func TestRemoveSessionHookCleansUpAfterItself(t *testing.T) {
	added, err := ClaudeSettings.SetSessionHook([]byte(`{"model":"opus"}`))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := ClaudeSettings.RemoveSessionHook(added)
	if err != nil || strings.Contains(string(settings), "hooks") || !strings.Contains(string(settings), "opus") {
		t.Errorf("got %s, %v", settings, err)
	}
}

func TestRemoveSessionHookKeepsTheUsersHooks(t *testing.T) {
	original := `{"hooks":{"SessionStart":[{"hooks":[` + userHookJSON + `,` + sklHookJSON + `]},{"hooks":[` + sklHookJSON + `]}],"Stop":[{"hooks":[]}]}}`
	settings, err := ClaudeSettings.RemoveSessionHook([]byte(original))
	if err != nil || ClaudeSettings.HasSessionHook(settings) || !strings.Contains(string(settings), "echo mine") || !strings.Contains(string(settings), `"Stop"`) {
		t.Errorf("got %s, %v", settings, err)
	}
}

func TestRemoveSessionHookLeavesOtherFilesUntouched(t *testing.T) {
	original := `{"model":   "opus"}`
	if settings, err := ClaudeSettings.RemoveSessionHook([]byte(original)); err != nil || string(settings) != original {
		t.Errorf("got %s, %v", settings, err)
	}
	if ClaudeSettings.HasSessionHook(nil) {
		t.Error("HasSessionHook should be false without a file")
	}
}

func TestCodexHooksNameTheirOwnFileAndAgent(t *testing.T) {
	original := `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"echo mine","timeout":5}]}]}}`
	added, err := CodexHooks.SetSessionHook([]byte(original))
	if err != nil || !strings.Contains(string(added), "skl hook session --agent codex") || !strings.Contains(string(added), `"timeout": 5`) {
		t.Errorf("SetSessionHook = %s, %v", added, err)
	}
	if strings.Index(string(added), "echo mine") > strings.Index(string(added), hookSignature) {
		t.Errorf("skl's hook should come after the user's hooks:\n%s", added)
	}
	removed, err := CodexHooks.RemoveSessionHook(added)
	if err != nil || CodexHooks.HasSessionHook(removed) || !strings.Contains(string(removed), "echo mine") {
		t.Errorf("RemoveSessionHook = %s, %v", removed, err)
	}
	for _, broken := range []string{"null", "{", "{} {}", `{"hooks":[]}`, `{"hooks":{"SessionStart":{}}}`} {
		if _, err := CodexHooks.SetSessionHook([]byte(broken)); err == nil || !strings.Contains(err.Error(), "hooks.json") {
			t.Errorf("SetSessionHook(%q) should fail and name hooks.json: %v", broken, err)
		}
	}
}

func TestCursorHooksUseTheirOwnFormat(t *testing.T) {
	added, err := CursorHooks.SetSessionHook(nil)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Version int
		Hooks   map[string][]map[string]string
	}
	if err := json.Unmarshal(added, &file); err != nil || file.Version != 1 || file.Hooks["sessionStart"][0]["command"] != CursorHooks.command {
		t.Errorf("Cursor needs a version and a flat list of hooks: %v\n%s", err, added)
	}
	if again, err := CursorHooks.SetSessionHook(added); err != nil || string(again) != string(added) {
		t.Errorf("a second setup should change nothing: %s, %v", again, err)
	}
	removed, err := CursorHooks.RemoveSessionHook(added)
	if err != nil || CursorHooks.HasSessionHook(removed) || !strings.Contains(string(removed), `"version": 1`) || !strings.Contains(string(removed), `"hooks": {}`) {
		t.Errorf("Cursor rejects a file without version and hooks: %s, %v", removed, err)
	}

	original := `{"version":2,"hooks":{"sessionStart":[{"command":"echo mine","timeout":5},{"command":"/old/skl hook session"}],"stop":[{"command":"echo bye"}]}}`
	added, err = CursorHooks.SetSessionHook([]byte(original))
	if err != nil || strings.Contains(string(added), "/old/skl") || strings.Count(string(added), hookSignature) != 1 {
		t.Errorf("an older skl hook should be refreshed: %s, %v", added, err)
	}
	removed, err = CursorHooks.RemoveSessionHook(added)
	if err != nil || CursorHooks.HasSessionHook(removed) {
		t.Errorf("RemoveSessionHook = %s, %v", removed, err)
	}
	for _, want := range []string{`"version": 2`, "echo mine", `"timeout": 5`, "echo bye"} {
		if !strings.Contains(string(added), want) || !strings.Contains(string(removed), want) {
			t.Errorf("the user's %q should stay:\n%s\n%s", want, added, removed)
		}
	}
}

func TestDroidHooksSitAtTheTopLevel(t *testing.T) {
	added, err := DroidHooks.SetSessionHook(nil)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string][]struct {
		Hooks []map[string]string
	}
	if err := json.Unmarshal(added, &file); err != nil || len(file) != 1 || file["SessionStart"][0].Hooks[0]["command"] != DroidHooks.command {
		t.Errorf("Droid's hooks.json lists events at the top, with no hooks object: %v\n%s", err, added)
	}
	original := `{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"echo mine","timeout":5}]}],"Stop":[{"hooks":[{"type":"command","command":"echo bye"}]}]}`
	added, err = DroidHooks.SetSessionHook([]byte(original))
	if err != nil || strings.Contains(string(added), `"hooks": {`) || !strings.Contains(string(added), "skl hook session --agent droid") {
		t.Errorf("SetSessionHook = %s, %v", added, err)
	}
	if again, err := DroidHooks.SetSessionHook(added); err != nil || string(again) != string(added) {
		t.Errorf("a second setup should change nothing: %s, %v", again, err)
	}
	removed, err := DroidHooks.RemoveSessionHook(added)
	if err != nil || DroidHooks.HasSessionHook(removed) {
		t.Errorf("RemoveSessionHook = %s, %v", removed, err)
	}
	for _, want := range []string{"echo mine", `"timeout": 5`, "echo bye"} {
		if !strings.Contains(string(removed), want) {
			t.Errorf("the user's %q should stay:\n%s", want, removed)
		}
	}
	if removed, _ := DroidHooks.RemoveSessionHook([]byte(droidOnlyHook())); !IsEmpty(removed) {
		t.Errorf("removing skl's only hook should leave an empty file: %s", removed)
	}
	for _, broken := range []string{"null", "{", `{"SessionStart":{}}`} {
		if _, err := DroidHooks.SetSessionHook([]byte(broken)); err == nil || !strings.Contains(err.Error(), "hooks.json") {
			t.Errorf("SetSessionHook(%q) should fail and name hooks.json: %v", broken, err)
		}
	}
}

func droidOnlyHook() string {
	added, _ := DroidHooks.SetSessionHook(nil)
	return string(added)
}

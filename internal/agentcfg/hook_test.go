package agentcfg

import (
	"strings"
	"testing"
)

const (
	sklHookJSON  = `{"type":"command","command":"` + hookCommand + `"}`
	userHookJSON = `{"type":"command","command":"echo mine"}`
)

func TestSetSessionHookCreatesSettings(t *testing.T) {
	settings, err := SetSessionHook(nil)
	if err != nil || !strings.Contains(string(settings), `"SessionStart"`) || !HasHook(settings) {
		t.Fatalf("hook missing: %s, %v", settings, err)
	}
	if again, err := SetSessionHook(settings); err != nil || string(again) != string(settings) {
		t.Errorf("a second run must change nothing: %s, %v", again, err)
	}
}

func TestSetSessionHookKeepsOtherSettings(t *testing.T) {
	original := `{"model":"opus","big":12345678901234567890,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"rtk hook claude"}]}],"SessionStart":[{"hooks":[` + userHookJSON + `]}]}}`
	settings, err := SetSessionHook([]byte(original))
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
	settings, err := SetSessionHook([]byte(original))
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
		if settings, err := SetSessionHook([]byte(original)); err == nil || settings != nil {
			t.Errorf("SetSessionHook(%q) = %q, %v; want only an error", original, settings, err)
		}
		if settings, err := RemoveSessionHook([]byte(original)); err == nil || settings != nil {
			t.Errorf("RemoveSessionHook(%q) = %q, %v; want only an error", original, settings, err)
		}
		if HasHook([]byte(original)) {
			t.Errorf("HasHook(%q) should be false", original)
		}
	}
	if _, err := SetSessionHook([]byte("{\"model\":\"opus\"}\n\n  \n")); err != nil {
		t.Errorf("trailing whitespace should be accepted: %v", err)
	}
}

func TestRemoveSessionHookCleansUpAfterItself(t *testing.T) {
	added, err := SetSessionHook([]byte(`{"model":"opus"}`))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := RemoveSessionHook(added)
	if err != nil || strings.Contains(string(settings), "hooks") || !strings.Contains(string(settings), "opus") {
		t.Errorf("got %s, %v", settings, err)
	}
}

func TestRemoveSessionHookKeepsTheUsersHooks(t *testing.T) {
	original := `{"hooks":{"SessionStart":[{"hooks":[` + userHookJSON + `,` + sklHookJSON + `]},{"hooks":[` + sklHookJSON + `]}],"Stop":[{"hooks":[]}]}}`
	settings, err := RemoveSessionHook([]byte(original))
	if err != nil || HasHook(settings) || !strings.Contains(string(settings), "echo mine") || !strings.Contains(string(settings), `"Stop"`) {
		t.Errorf("got %s, %v", settings, err)
	}
}

func TestRemoveSessionHookLeavesOtherFilesUntouched(t *testing.T) {
	original := `{"model":   "opus"}`
	if settings, err := RemoveSessionHook([]byte(original)); err != nil || string(settings) != original {
		t.Errorf("got %s, %v", settings, err)
	}
	if HasHook(nil) {
		t.Error("HasHook should be false without a file")
	}
}

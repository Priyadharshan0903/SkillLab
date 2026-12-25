package agentcfg

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAntigravityHooksAreNamed(t *testing.T) {
	added, err := AntigravityHooks.SetSessionHook(nil)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]map[string][]map[string]string
	if err := json.Unmarshal(added, &file); err != nil || file["skilllab"]["SessionStart"][0]["command"] != AntigravityHooks.command || file["skilllab"]["SessionStart"][0]["type"] != "command" {
		t.Errorf("skl's hook should be named skilllab, with the event inside it: %v\n%s", err, added)
	}

	original := `{"my-linter":{"PostToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./lint.sh","timeout":10}]}]}}`
	added, err = AntigravityHooks.SetSessionHook([]byte(original))
	if err != nil || !AntigravityHooks.HasSessionHook(added) {
		t.Fatalf("SetSessionHook = %s, %v", added, err)
	}
	if again, err := AntigravityHooks.SetSessionHook(added); err != nil || string(again) != string(added) {
		t.Errorf("a second setup should change nothing: %s, %v", again, err)
	}
	disabled := strings.Replace(string(added), `"skilllab": {`, `"skilllab": {"enabled": false, `, 1)
	if kept, err := AntigravityHooks.SetSessionHook([]byte(disabled)); err != nil || !strings.Contains(string(kept), `"enabled": false`) {
		t.Errorf("a refresh should keep the user's enabled switch: %s, %v", kept, err)
	}
	removed, err := AntigravityHooks.RemoveSessionHook(added)
	if err != nil || AntigravityHooks.HasSessionHook(removed) || strings.Contains(string(removed), "skilllab") || !strings.Contains(string(removed), "./lint.sh") {
		t.Errorf("RemoveSessionHook should take out only skl's entry: %s, %v", removed, err)
	}
	if again, err := AntigravityHooks.RemoveSessionHook([]byte(original)); err != nil || string(again) != original {
		t.Errorf("a file without skl's hook should stay as it is: %s, %v", again, err)
	}
	if removed, _ := AntigravityHooks.RemoveSessionHook(must(AntigravityHooks.SetSessionHook(nil))); !IsEmpty(removed) {
		t.Errorf("removing skl's only hook should leave an empty file: %s", removed)
	}
}

func TestAntigravityHooksLeaveSomeoneElsesSkilllabAlone(t *testing.T) {
	for _, broken := range []string{
		"null",
		`{"skilllab":"x"}`,
		`{"skilllab":{"SessionStart":{}}}`,
		`{"skilllab":{"SessionStart":[{"type":"command","command":"./mine.sh"}]}}`,
	} {
		if _, err := AntigravityHooks.SetSessionHook([]byte(broken)); err == nil || !strings.Contains(err.Error(), "hooks.json") {
			t.Errorf("SetSessionHook(%q) should fail and name hooks.json: %v", broken, err)
		}
		if AntigravityHooks.HasSessionHook([]byte(broken)) {
			t.Errorf("HasSessionHook(%q) should be false", broken)
		}
	}
}

func must(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}

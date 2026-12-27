package agentcfg

import (
	"strings"
	"testing"
)

func TestSetSkillOverrides(t *testing.T) {
	start := []byte(`{"model": "opus", "skillOverrides": {"mine": "off", "old": "user-invocable-only"}}`)
	out, owned, err := SetSkillOverrides(start, []string{"go-review", "mine"}, []string{"old", "mine"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, `"go-review": "user-invocable-only"`) || !strings.Contains(text, `"mine": "off"`) || strings.Contains(text, `"old"`) || !strings.Contains(text, `"model": "opus"`) {
		t.Errorf("settings:\n%s", text)
	}
	if strings.Join(owned, ",") != "go-review" {
		t.Errorf("owned = %v, want only go-review: the user's own value for mine stays theirs", owned)
	}
	out, _, err = SetSkillOverrides(out, nil, []string{"go-review"})
	if err != nil || strings.Contains(string(out), "go-review") || !strings.Contains(string(out), `"mine": "off"`) {
		t.Errorf("after removing go-review: %s, %v", out, err)
	}
	if out, _, _ := SetSkillOverrides([]byte(`{"skillOverrides": {"a": "user-invocable-only"}}`), nil, []string{"a"}); strings.Contains(string(out), "skillOverrides") {
		t.Errorf("an empty skillOverrides should go: %s", out)
	}
	if _, _, err := SetSkillOverrides([]byte(`{"skillOverrides": []}`), []string{"a"}, nil); err == nil {
		t.Error("a skillOverrides that isn't an object should be left alone")
	}
}

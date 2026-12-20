package agentcfg

import (
	"strings"
	"testing"
)

const block = "<!-- skl:begin (managed) -->\nUse skl.\n<!-- skl:end -->"

func TestSetBlock(t *testing.T) {
	// Appended after the user's own text, which is kept.
	out, changed, err := SetBlock("# Mine\n\nBe brief.\n", block)
	if err != nil || !changed || out != "# Mine\n\nBe brief.\n\n"+block+"\n" {
		t.Fatalf("append: %q %v %v", out, changed, err)
	}
	// A second run changes nothing.
	if again, changed, err := SetBlock(out, block); err != nil || changed || again != out {
		t.Errorf("repeat: %q %v %v", again, changed, err)
	}
	// A newer block replaces the old one in place, between the user's text.
	newer := strings.Replace(block, "Use skl.", "Use skl, newer.", 1)
	mid := "before\n" + block + "\nafter\n"
	out, changed, err = SetBlock(mid, newer)
	if err != nil || !changed || out != "before\n"+newer+"\nafter\n" {
		t.Errorf("replace: %q %v %v", out, changed, err)
	}
	// An empty file just gets the block.
	if out, _, _ := SetBlock("", block); out != block+"\n" {
		t.Errorf("empty: %q", out)
	}
}

func TestSetBlockRefusesBrokenMarkers(t *testing.T) {
	for _, text := range []string{"<!-- skl:begin\nno end", "no start\n<!-- skl:end -->"} {
		if out, changed, err := SetBlock(text, block); err == nil || changed || out != text {
			t.Errorf("%q: want an error and no change, got %q %v %v", text, out, changed, err)
		}
	}
	if _, _, err := SetBlock("x", "no markers"); err == nil {
		t.Error("a block without markers should be rejected")
	}
}

const command = HookCommand

func TestSetSessionHookCreatesSettings(t *testing.T) {
	out, changed, err := SetSessionHook(nil, command)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if !strings.Contains(string(out), `"SessionStart"`) || !strings.Contains(string(out), "skl hook session") {
		t.Errorf("hook missing: %s", out)
	}
	if again, changed, err := SetSessionHook(out, command); err != nil || changed || string(again) != string(out) {
		t.Errorf("a second run must change nothing: %v %v", changed, err)
	}
}

func TestSetSessionHookKeepsTheRest(t *testing.T) {
	in := `{"model":"opus","big":12345678901234567890,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"rtk hook claude"}]}],"SessionStart":[{"hooks":[{"type":"command","command":"echo mine"}]}]}}`
	out, changed, err := SetSessionHook([]byte(in), command)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	for _, want := range []string{`"model": "opus"`, "rtk hook claude", "echo mine", "12345678901234567890", "skl hook session"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("lost %q:\n%s", want, out)
		}
	}
}

func TestSetSessionHookReplacesAnOlderCommand(t *testing.T) {
	old := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/old/place/skl hook session"}]}]}}`
	out, changed, err := SetSessionHook([]byte(old), command)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if strings.Contains(string(out), "/old/place") || strings.Count(string(out), "skl hook session") != 1 {
		t.Errorf("should update the hook, not add a second one:\n%s", out)
	}
}

func TestSetSessionHookLeavesOddFilesAlone(t *testing.T) {
	for _, in := range []string{`{"model": }`, `// comment` + "\n{}", `{"hooks":[]}`, `{"hooks":{"SessionStart":{}}}`} {
		if out, changed, err := SetSessionHook([]byte(in), command); err == nil || changed || out != nil {
			t.Errorf("%q: want an error and nothing written, got %q %v %v", in, out, changed, err)
		}
	}
}

func TestRemoveBlock(t *testing.T) {
	text := "# Mine\n\nBe brief.\n"
	added, _, _ := SetBlock(text, block)
	if !HasBlock(added) || HasBlock(text) {
		t.Error("HasBlock is wrong")
	}
	if out, changed, err := RemoveBlock(added); err != nil || !changed || out != text {
		t.Errorf("remove should restore the original: %q %v %v", out, changed, err)
	}
	if out, changed, err := RemoveBlock(text); err != nil || changed || out != text {
		t.Errorf("nothing to remove: %q %v %v", out, changed, err)
	}
	mid, _, _ := SetBlock("before\n\nafter\n", block)
	mid = strings.Replace(mid, "\n\n"+block+"\n", "\n\n"+block+"\n\nafter2\n", 1)
	if out, _, _ := RemoveBlock(mid); strings.Contains(out, "skl:") || !strings.Contains(out, "after2") {
		t.Errorf("only the block should go: %q", out)
	}
	if out, _, _ := RemoveBlock(block + "\n"); out != "" {
		t.Errorf("a file holding only the block should end up empty: %q", out)
	}
	if _, _, err := RemoveBlock("<!-- skl:begin\nno end"); err == nil {
		t.Error("broken markers should be an error")
	}
}

func TestRemoveSessionHook(t *testing.T) {
	// Only ours: everything it created goes, and unrelated settings stay.
	added, _, _ := SetSessionHook([]byte(`{"model":"opus"}`), command)
	if !HasHook(added) {
		t.Fatal("HasHook should see the hook")
	}
	out, changed, err := RemoveSessionHook(added)
	if err != nil || !changed || HasHook(out) || strings.Contains(string(out), "hooks") || !strings.Contains(string(out), "opus") {
		t.Errorf("remove: %s %v %v", out, changed, err)
	}
	// Someone else's hook next to ours survives, in the same group or another.
	mixed := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo mine"},{"type":"command","command":"` + command + `"}]},{"hooks":[{"type":"command","command":"` + command + `"}]}],"Stop":[{"hooks":[]}]}}`
	out, changed, err = RemoveSessionHook([]byte(mixed))
	if err != nil || !changed || strings.Contains(string(out), "skl hook session") || !strings.Contains(string(out), "echo mine") || !strings.Contains(string(out), `"Stop"`) {
		t.Errorf("mixed: %s %v %v", out, changed, err)
	}
	// Nothing to remove leaves the bytes exactly as they were.
	in := []byte(`{"model":   "opus"}`)
	if out, changed, err := RemoveSessionHook(in); err != nil || changed || string(out) != string(in) {
		t.Errorf("untouched file: %s %v %v", out, changed, err)
	}
	if HasHook([]byte("{ not json")) || HasHook(nil) {
		t.Error("HasHook should be false for unusable files")
	}
}

// Found in verification: these used to crash or silently drop content.
func TestSettingsThatAreNotOneObject(t *testing.T) {
	for _, in := range []string{"null", "{\"model\":\"opus\"}\n// keep me", `{"model":"opus"} {"x":1}`, `{"a":1}]`} {
		if out, changed, err := SetSessionHook([]byte(in), command); err == nil || changed || out != nil {
			t.Errorf("SetSessionHook(%q): want an error and nothing written, got %q %v %v", in, out, changed, err)
		}
		if out, changed, err := RemoveSessionHook([]byte(in)); err == nil || changed || out != nil {
			t.Errorf("RemoveSessionHook(%q): want an error and nothing written, got %q %v %v", in, out, changed, err)
		}
	}
	// Trailing whitespace after the object is fine.
	if _, _, err := SetSessionHook([]byte("{\"model\":\"opus\"}\n\n  \n"), command); err != nil {
		t.Errorf("trailing whitespace should be accepted: %v", err)
	}
}

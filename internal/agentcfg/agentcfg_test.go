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

const command = `sh "/home/me/.skilllab/hooks/session.sh"`

func TestSetSessionHookCreatesSettings(t *testing.T) {
	out, changed, err := SetSessionHook(nil, command)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if !strings.Contains(string(out), `"SessionStart"`) || !strings.Contains(string(out), "session.sh") {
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
	for _, want := range []string{`"model": "opus"`, "rtk hook claude", "echo mine", "12345678901234567890", "session.sh"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("lost %q:\n%s", want, out)
		}
	}
}

func TestSetSessionHookReplacesAnOlderCommand(t *testing.T) {
	old := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"sh /old/place/.skilllab/hooks/session.sh"}]}]}}`
	out, changed, err := SetSessionHook([]byte(old), command)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if strings.Contains(string(out), "/old/place") || strings.Count(string(out), "session.sh") != 1 {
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

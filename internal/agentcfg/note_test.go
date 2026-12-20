package agentcfg

import (
	"strings"
	"testing"
)

const note = "<!-- skl:begin (managed) -->\nUse skl.\n<!-- skl:end -->"

func TestSetNote(t *testing.T) {
	newerNote := strings.Replace(note, "Use skl.", "Use skl, newer.", 1)
	tests := map[string]struct{ text, note, want string }{
		"appends after the user's text":       {"# Mine\n\nBe brief.\n", note, "# Mine\n\nBe brief.\n\n" + note + "\n"},
		"changes nothing when repeated":       {"# Mine\n\n" + note + "\n", note, "# Mine\n\n" + note + "\n"},
		"replaces an older note in its place": {"before\n" + note + "\nafter\n", newerNote, "before\n" + newerNote + "\nafter\n"},
		"fills an empty file":                 {"", note, note + "\n"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := SetNote(tt.text, tt.note); err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestBrokenMarkersAreRefused(t *testing.T) {
	for _, text := range []string{"<!-- skl:begin\nno end", "no start\n<!-- skl:end -->"} {
		if got, err := SetNote(text, note); err == nil || got != text {
			t.Errorf("SetNote(%q) = %q, %v; want an error and no change", text, got, err)
		}
		if got, err := RemoveNote(text); err == nil || got != text {
			t.Errorf("RemoveNote(%q) = %q, %v; want an error and no change", text, got, err)
		}
	}
	if _, err := SetNote("x", "no markers"); err == nil {
		t.Error("a note without markers should be rejected")
	}
}

func TestRemoveNote(t *testing.T) {
	tests := map[string]struct{ text, want string }{
		"restores the original":     {"# Mine\n\nBe brief.\n\n" + note + "\n", "# Mine\n\nBe brief.\n"},
		"leaves other text alone":   {"# Mine\n", "# Mine\n"},
		"keeps text on both sides":  {"before\n\n" + note + "\n\nafter\n", "before\n\nafter\n"},
		"empties a file of only it": {note + "\n", ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := RemoveNote(tt.text); err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestHasNote(t *testing.T) {
	if !HasNote("# Mine\n\n"+note) || HasNote("# Mine") || HasNote("<!-- skl:begin") {
		t.Error("HasNote should only see a complete note")
	}
}

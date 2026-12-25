package agentcfg

import (
	"strings"
	"testing"
)

func TestKimiConfigKeepsTheUsersText(t *testing.T) {
	original := "# my settings\ndefault_model = \"kimi-k2\"\n\n[[hooks]]\nevent = \"Notification\"\ncommand = \"notify\"\n"
	added, err := KimiConfig.SetSessionHook([]byte(original))
	if err != nil || !strings.HasPrefix(string(added), original) || !KimiConfig.HasSessionHook(added) {
		t.Fatalf("the hook should go after the user's text: %v\n%s", err, added)
	}
	for _, want := range []string{"[[hooks]]\nevent = \"SessionStart\"\n", `command = "command -v skl >/dev/null 2>&1 && skl hook session --agent kimi || true"`} {
		if !strings.Contains(string(added), want) {
			t.Errorf("config.toml should contain %q:\n%s", want, added)
		}
	}
	if again, err := KimiConfig.SetSessionHook(added); err != nil || string(again) != string(added) {
		t.Errorf("a second setup should change nothing: %v\n%s", err, again)
	}
	if removed, err := KimiConfig.RemoveSessionHook(added); err != nil || string(removed) != original {
		t.Errorf("RemoveSessionHook should give back the original: %v\n%q", err, removed)
	}
	if removed, err := KimiConfig.RemoveSessionHook([]byte(original)); err != nil || string(removed) != original {
		t.Errorf("a file without skl's block should stay as it is: %v", err)
	}
}

func TestKimiConfigRefreshesAnOlderBlock(t *testing.T) {
	older := "a = 1\n\n# skl:begin old\n[[hooks]]\nevent = \"SessionStart\"\ncommand = \"/old/skl hook session\"\n# skl:end\n\n[other]\nb = 2\n"
	added, err := KimiConfig.SetSessionHook([]byte(older))
	if err != nil || strings.Contains(string(added), "/old/skl") || !strings.HasSuffix(string(added), "# skl:end\n\n[other]\nb = 2\n") {
		t.Errorf("the block should be refreshed where it is: %v\n%s", err, added)
	}
	removed, err := KimiConfig.RemoveSessionHook(added)
	if err != nil || string(removed) != "a = 1\n\n[other]\nb = 2\n" {
		t.Errorf("RemoveSessionHook = %q, %v", removed, err)
	}
}

func TestKimiConfigStartsAnEmptyFile(t *testing.T) {
	added, err := KimiConfig.SetSessionHook(nil)
	if err != nil || !strings.HasPrefix(string(added), "# skl:begin") || !strings.HasSuffix(string(added), "# skl:end\n") {
		t.Errorf("SetSessionHook(nil) = %q, %v", added, err)
	}
	if removed, _ := KimiConfig.RemoveSessionHook(added); !IsEmpty(removed) {
		t.Errorf("removing skl's only block should leave nothing: %q", removed)
	}
}

func TestKimiConfigRefusesFilesItCantEditSafely(t *testing.T) {
	for _, broken := range []string{
		"hooks = []\n",
		"[hooks]\nx = 1\n",
		"[hooks.extra]\nx = 1\n",
		"# skl:begin\n[[hooks]]\n",
		"# skl:end\n",
		"# skl:begin\n# skl:end\n# skl:begin\n# skl:end\n",
	} {
		if _, err := KimiConfig.SetSessionHook([]byte(broken)); err == nil || !strings.Contains(err.Error(), "config.toml") {
			t.Errorf("SetSessionHook(%q) should fail and name config.toml: %v", broken, err)
		}
	}
	for _, fine := range []string{"[other]\nhooks = 1\n", "[[hooks]]\nevent = \"Stop\"\ncommand = \"x\"\n"} {
		if _, err := KimiConfig.SetSessionHook([]byte(fine)); err != nil {
			t.Errorf("SetSessionHook(%q) should work: %v", fine, err)
		}
	}
}

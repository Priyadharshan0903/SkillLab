package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// promptEnv sets up a library with a skill whose trigger is "hello skl", and
// a skill that only mentions the phrase in its description.
func promptEnv(t *testing.T) (e *env, clone string) {
	t.Helper()
	e = newEnv(t)
	_, clone = e.remote()
	e.write(filepath.Join(clone, "skills", "my-first-skill", "SKILL.md"),
		"---\nname: my-first-skill\ndescription: Give a pirate greeting.\nmetadata:\n  triggers: [\"hello skl\"]\n---\n\nSay ahoy.\n")
	e.skill(clone, "greeter", "Answers hello skl with a plain hello.")
	e.ok("index")
	return e, clone
}

func (e *env) prompt(prompt string) string {
	e.t.Helper()
	input, _ := json.Marshal(map[string]string{"prompt": prompt, "session_id": "x", "hook_event_name": "UserPromptSubmit"})
	return e.hookInput(string(input))
}

func (e *env) hookInput(input string) string {
	e.t.Helper()
	old := stdin
	stdin = strings.NewReader(input)
	defer func() { stdin = old }()
	out, code := e.run("hook", "prompt", "--agent", "codex")
	if code != 0 {
		e.t.Fatalf("the hook must never fail, got exit %d:\n%s", code, out)
	}
	return out
}

func hint(t *testing.T, out string) string {
	t.Helper()
	if strings.TrimSpace(out) == "" {
		return ""
	}
	var parsed struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid hook output: %v\n%s", err, out)
	}
	if parsed.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Errorf("hookEventName = %q", parsed.HookSpecificOutput.HookEventName)
	}
	return parsed.HookSpecificOutput.AdditionalContext
}

func TestPromptHookMatchesWholeTrigger(t *testing.T) {
	e, _ := promptEnv(t)
	for _, prompt := range []string{"hello skl", " HELLO SKL ", "Hello\tskl\n"} {
		got := hint(t, e.prompt(prompt))
		if !strings.Contains(got, "my-first-skill") || !strings.Contains(got, "skl show my-first-skill --source "+filepath.Join(filepath.Dir(e.repo), "remote.git")+" --json") || strings.Contains(got, "greeter") {
			t.Errorf("%q: hint = %q", prompt, got)
		}
		if strings.Contains(got, "skl add") {
			t.Errorf("the hint must not install anything: %q", got)
		}
	}
	for _, prompt := range []string{"hello", "hello sklab", `Explain "hello skl"`, "hello skl please", "plan my day", ""} {
		if got := e.prompt(prompt); got != "" {
			t.Errorf("%q should stay silent, got %s", prompt, got)
		}
	}
}

func TestPromptHookAsksWhenTwoSkillsShareATrigger(t *testing.T) {
	e, _ := promptEnv(t)
	second := filepath.Join(filepath.Dir(e.repo), "team-skills")
	e.git(second, "init", "--quiet")
	e.write(filepath.Join(second, "skills", "team-greeting", "SKILL.md"),
		"---\nname: team-greeting\ndescription: Greet the team.\nmetadata:\n  triggers: [\"Hello SKL\"]\n---\n")
	e.commit(second)
	e.ok("init", "--repo", second)
	e.ok("index", "--source", second)
	got := hint(t, e.prompt("hello skl"))
	if !strings.Contains(got, "my-first-skill") || !strings.Contains(got, "team-greeting") || !strings.Contains(got, "Ask the user which one") {
		t.Errorf("a shared trigger must not pick one skill silently: %q", got)
	}
}

func TestPromptHookSeesIndexChangesAtOnce(t *testing.T) {
	e, clone := promptEnv(t)
	if got := e.prompt("ahoy matey"); got != "" {
		t.Fatalf("no trigger yet, got %s", got)
	}
	path := filepath.Join(clone, "skills", "my-first-skill", "SKILL.md")
	e.write(path, strings.Replace(e.read(path), `["hello skl"]`, `["hello skl", "ahoy matey"]`, 1))
	e.ok("index")
	if got := hint(t, e.prompt("ahoy matey")); !strings.Contains(got, "my-first-skill") {
		t.Errorf("the new trigger should match on the next prompt: %q", got)
	}
}

// TestPromptHookReadsOnlyTheIndex removes every SKILL.md after indexing: the
// hook still matches, so it never reads skill bodies.
func TestPromptHookReadsOnlyTheIndex(t *testing.T) {
	e, clone := promptEnv(t)
	if err := os.RemoveAll(filepath.Join(clone, "skills")); err != nil {
		t.Fatal(err)
	}
	if got := hint(t, e.prompt("hello skl")); !strings.Contains(got, "my-first-skill") {
		t.Errorf("hint = %q", got)
	}
}

func TestPromptHookStaysQuietOnBadInput(t *testing.T) {
	e, clone := promptEnv(t)
	for _, input := range []string{"", "not json", `{"prompt": 5}`, `null`, strings.Repeat("x", maxPromptInput+10)} {
		if got := e.hookInput(input); got != "" {
			t.Errorf("input %.20q should print nothing, got %s", input, got)
		}
	}
	e.write(filepath.Join(clone, "index.json"), "{ broken")
	if got := e.prompt("hello skl"); got != "" {
		t.Errorf("an unreadable index should print nothing, got %s", got)
	}
	e.write(filepath.Join(e.home, ".skilllab", "config.json"), "{ broken")
	if got := e.prompt("hello skl"); got != "" {
		t.Errorf("a broken config should print nothing, got %s", got)
	}
	if _, code := e.run("hook", "prompt", "--agent", "cursor"); code == 0 {
		t.Error("cursor has no prompt hook that can add context")
	}
}

func TestSetupCodexPromptHook(t *testing.T) {
	e := newEnv(t)
	e.remote()
	hooks := filepath.Join(e.home, ".codex", "hooks.json")
	e.write(hooks, `{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"keep me"}]}]}}`)
	if out := e.ok("setup", "--codex-prompt-hook", "--dry-run"); !strings.Contains(out, "skl hook prompt --agent codex") {
		t.Errorf("the preview should show the hook:\n%s", out)
	}
	e.fails("needs a yes", "setup", "--codex-prompt-hook")
	e.ok("setup", "--codex-hook", "--codex-prompt-hook", "--yes")
	got := e.read(hooks)
	for _, want := range []string{"keep me", "skl hook prompt --agent codex", "skl hook session --agent codex", "UserPromptSubmit", "SessionStart"} {
		if !strings.Contains(got, want) {
			t.Errorf("hooks.json should contain %q:\n%s", want, got)
		}
	}
	if out := e.ok("setup", "--show"); !strings.Contains(out, "[ok] Codex prompt hook") {
		t.Errorf("show should report the prompt hook:\n%s", out)
	}
	e.ok("setup", "--uninstall", "--codex-prompt-hook", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skl hook prompt") || !strings.Contains(got, "skl hook session") || !strings.Contains(got, "keep me") {
		t.Errorf("only the prompt hook should go:\n%s", got)
	}
	e.ok("setup", "--codex-prompt-hook", "--yes")
	e.ok("setup", "--uninstall", "--yes")
	if got := e.read(hooks); strings.Contains(got, "skl hook") || !strings.Contains(got, "keep me") {
		t.Errorf("uninstalling everything should remove both hooks and keep the user's:\n%s", got)
	}
}

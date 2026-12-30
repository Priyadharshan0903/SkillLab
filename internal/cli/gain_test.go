package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gainLine(t *testing.T, event gainEvent) string {
	t.Helper()
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

func TestSummarizeGain(t *testing.T) {
	now := time.Now().UTC()
	log := gainLine(t, gainEvent{Time: now, Event: gainSession, Agent: "codex", Avoided: 4000, Spent: 400, NotLoaded: 10}) +
		gainLine(t, gainEvent{Time: now, Event: gainSession, Agent: "claude-code", Avoided: 4000, Spent: 400, NotLoaded: 10}) +
		gainLine(t, gainEvent{Time: now, Event: gainCommand, Command: "search", Spent: 800}) +
		gainLine(t, gainEvent{Time: now, Event: gainCommand, Command: "search", Spent: 21, NoResults: true}) +
		gainLine(t, gainEvent{Time: now, Event: gainCommand, Command: "add", Spent: 600, Skills: []string{"pdf"}}) +
		gainLine(t, gainEvent{Time: now, Event: gainCommand, Command: "show", Spent: 2000, Skills: []string{"pdf"}}) +
		"{ this line was cut off\n" +
		`{"t":"2026-12-01T00:00:00Z","event":"party","spent":5}` + "\n" +
		gainLine(t, gainEvent{Time: now.AddDate(0, 0, -30), Event: gainSession, Avoided: 99999, Spent: 1})

	r := summarizeGain(strings.NewReader(log), now.AddDate(0, 0, -7))
	if r.Sessions != 2 || r.Commands != 4 {
		t.Errorf("sessions %d, commands %d, want 2 and 4", r.Sessions, r.Commands)
	}
	// 8000 characters avoided, 4221 spent: 2000 and 1056 tokens.
	if r.TokensAvoided != 2000 || r.TokensSpent != 1056 || r.NetSaved != 944 || r.NetPercent != 47.2 {
		t.Errorf("avoided %d, spent %d, net %d (%.1f%%), want 2000, 1056, 944 (47.2%%)", r.TokensAvoided, r.TokensSpent, r.NetSaved, r.NetPercent)
	}
	if r.NoResults != 1 || r.DamagedLines != 2 {
		t.Errorf("no results %d, damaged %d, want 1 and 2", r.NoResults, r.DamagedLines)
	}
	if len(r.ByCommand) != 4 || r.ByCommand[0].Name != "show" || r.ByCommand[0].Tokens != 500 {
		t.Errorf("by command = %+v", r.ByCommand)
	}
	if hook := r.ByCommand[3]; hook.Name != "hook session" && r.ByCommand[2].Name != "hook session" {
		t.Errorf("the session hook should be a row: %+v", r.ByCommand)
	}
	if len(r.BySkill) != 1 || r.BySkill[0] != (gainRow{Name: "pdf", Runs: 2, Adds: 1, Shows: 1, Tokens: 650, Average: 325}) {
		t.Errorf("by skill = %+v", r.BySkill)
	}

	all := summarizeGain(strings.NewReader(log), time.Time{})
	if all.Sessions != 3 {
		t.Errorf("with no --days every session counts, got %d", all.Sessions)
	}
}

func TestSummarizeGainShowsANegativeNet(t *testing.T) {
	now := time.Now().UTC()
	log := gainLine(t, gainEvent{Time: now, Event: gainSession, Avoided: 400, Spent: 600}) +
		gainLine(t, gainEvent{Time: now, Event: gainCommand, Command: "list", Spent: 4000})
	r := summarizeGain(strings.NewReader(log), time.Time{})
	if r.NetSaved != -1050 || r.NetPercent != -1050 {
		t.Errorf("net %d (%.1f%%), want -1050 (-1050%%)", r.NetSaved, r.NetPercent)
	}
	if got := bar(r.NetSaved, r.TokensAvoided, 10); got != strings.Repeat("░", 10) {
		t.Errorf("a negative net should show an empty meter, got %q", got)
	}
}

func (e *env) gainEvents() []gainEvent {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.home, ".skilllab", gainFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		e.t.Fatal(err)
	}
	var events []gainEvent
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var event gainEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			e.t.Fatalf("bad log line %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

func TestGainRecordsSessionsAndCommandOutput(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("add", "go-review")

	out := e.ok("hook", "session")
	events := e.gainEvents()
	if len(events) != 1 || events[0].Event != gainSession {
		t.Fatalf("one session should be recorded: %+v", events)
	}
	session := events[0]
	// k8s-debug isn't installed; go-review is, in this project.
	if want := len("k8s-debug") + len("Debug pods.") + listingOverhead; session.NotLoaded != 1 || session.Avoided != want {
		t.Errorf("session avoided %d over %d skills, want %d over 1", session.Avoided, session.NotLoaded, want)
	}
	if session.Spent != len(out) || session.Agent != "claude-code" {
		t.Errorf("session spent %d for %q, want %d for claude-code", session.Spent, session.Agent, len(out))
	}

	e.ok("search", "kubernetes")
	if got := len(e.gainEvents()); got != 1 {
		t.Errorf("output without --json isn't recorded, but the log has %d events", got)
	}
	searchOut := e.ok("search", "flowchart", "secret-words", "--json")
	showOut := e.ok("show", "k8s-debug", "--json")
	events = e.gainEvents()
	if len(events) != 3 {
		t.Fatalf("want 3 events, got %+v", events)
	}
	if s := events[1]; s.Command != "search" || !s.NoResults || s.Spent != len(searchOut) {
		t.Errorf("search event = %+v, output was %d characters", s, len(searchOut))
	}
	if s := events[2]; s.Command != "show" || s.Spent != len(showOut) || len(s.Skills) != 1 || s.Skills[0] != "k8s-debug" {
		t.Errorf("show event = %+v", s)
	}
	raw := e.read(filepath.Join(e.home, ".skilllab", gainFile))
	for _, private := range []string{"secret-words", "flowchart", "Debug pods", "Review Go"} {
		if strings.Contains(raw, private) {
			t.Errorf("the log should hold no search words or skill text, but has %q:\n%s", private, raw)
		}
	}

	report := e.ok("gain")
	for _, want := range []string{"Sessions:        1", "skl commands:    2", "Net saved:", "Efficiency:", "Searches with no results: 1", "hook session", "show"} {
		if !strings.Contains(report, want) {
			t.Errorf("skl gain should show %q:\n%s", want, report)
		}
	}
	if bySkill := e.ok("gain", "--by", "skill"); !strings.Contains(bySkill, "k8s-debug") {
		t.Errorf("skl gain --by skill should list k8s-debug:\n%s", bySkill)
	}
	var r gainReport
	if err := json.Unmarshal([]byte(e.ok("gain", "--json")), &r); err != nil || !r.Estimate || r.Sessions != 1 || r.Commands != 2 {
		t.Errorf("skl gain --json = %+v (%v)", r, err)
	}
	if got := len(e.gainEvents()); got != 3 {
		t.Errorf("skl gain itself isn't recorded, but the log has %d events", got)
	}
}

func TestGainNeverFailsACommand(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	if err := os.Mkdir(filepath.Join(e.home, ".skilllab", gainFile), 0o755); err != nil {
		t.Fatal(err)
	}
	e.ok("hook", "session")
	e.ok("search", "go", "--json")
	if _, code := e.run("gain"); code == 0 {
		t.Error("skl gain should say it can't read the log")
	}
}

func TestGainCanBeTurnedOff(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	t.Setenv(gainOffVariable, "off")
	e.ok("hook", "session")
	e.ok("list", "--json")
	if events := e.gainEvents(); len(events) != 0 {
		t.Errorf("SKL_GAIN=off should record nothing, got %+v", events)
	}
	if out := e.ok("gain"); !strings.Contains(out, "Nothing recorded yet") {
		t.Errorf("skl gain with no log = %q", out)
	}
}

func TestGainLogStaysSmall(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	path := filepath.Join(e.home, ".skilllab", gainFile)
	line := gainLine(t, gainEvent{Time: time.Now().UTC(), Event: gainCommand, Command: "list", Spent: 10})
	e.write(path, strings.Repeat(line, maxGainLog/len(line)+10))
	e.ok("list", "--json")
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxGainLog {
		t.Fatalf("the log should be trimmed below %d bytes: %v %v", maxGainLog, info.Size(), err)
	}
	if r := summarizeGain(strings.NewReader(e.read(path)), time.Time{}); r.DamagedLines != 0 || r.Commands == 0 {
		t.Errorf("trimming should keep whole lines: %+v", r)
	}
}

func TestUninstallRemovesTheGainLog(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("hook", "session")
	e.ok("list", "--json")
	path := filepath.Join(e.home, ".skilllab", gainFile)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the log should exist before uninstall:", err)
	}
	e.ok("uninstall", "--yes")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("skl uninstall should remove %s: %v", gainFile, err)
	}
}

// TestMenuLinksCountAsAvoided: a skill that skl setup --menus linked into the
// global folder is in the / menu but not in Claude's list of skills, so its
// listing is still kept out of the session.
func TestMenuLinksCountAsAvoided(t *testing.T) {
	e := newEnv(t)
	e.ok("init", "--repo", e.repo)
	e.ok("setup", "--menus", "--yes")
	if err := os.Remove(filepath.Join(e.home, ".skilllab", gainFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	e.ok("hook", "session")
	e.ok("hook", "session", "--agent", "codex")
	events := e.gainEvents()
	if len(events) != 2 {
		t.Fatalf("want 2 sessions, got %+v", events)
	}
	// go-review and k8s-debug are only links; skilllab is a real copy.
	claude, codex := events[0], events[1]
	full := len("go-review") + len("Review Go changes.") + len("k8s-debug") + len("Debug pods.") + 2*listingOverhead
	if claude.NotLoaded != 2 || claude.Avoided != full {
		t.Errorf("Claude Code: avoided %d over %d skills, want %d over 2", claude.Avoided, claude.NotLoaded, full)
	}
	// Codex lists a linked skill by name, so only its description is avoided.
	if want := len("Review Go changes.") + len("Debug pods."); codex.NotLoaded != 2 || codex.Avoided != want {
		t.Errorf("Codex: avoided %d over %d skills, want %d over 2", codex.Avoided, codex.NotLoaded, want)
	}
}

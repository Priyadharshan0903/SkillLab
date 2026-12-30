package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	gainFile = "gain.jsonl"
	// charsPerToken is the usual rough size of an English token. Every figure
	// that skl gain shows is an estimate made with it.
	charsPerToken = 4
	// listingOverhead is what an agent adds around each skill's name and
	// description in its list of skills, such as "- " and ": ".
	listingOverhead = 4
	// maxGainLog keeps the log small: past it, the older half is dropped.
	maxGainLog = 1 << 20
	// gainOffVariable turns recording off when it is set to "off".
	gainOffVariable = "SKL_GAIN"
)

// gainEvent is one line of ~/.skilllab/gain.jsonl. It holds sizes, counts and
// skill names only: never a prompt, a search's words or a skill's text.
type gainEvent struct {
	Time    time.Time `json:"t"`
	Event   string    `json:"event"`
	Agent   string    `json:"agent,omitempty"`
	Command string    `json:"command,omitempty"`
	// Avoided is the size, in characters, of the listings of library skills
	// that weren't installed when a session started.
	Avoided int `json:"avoided,omitempty"`
	// Spent is the size, in characters, of what skl printed.
	Spent     int      `json:"spent"`
	NotLoaded int      `json:"not_loaded,omitempty"`
	Skills    []string `json:"skills,omitempty"`
	NoResults bool     `json:"no_results,omitempty"`
}

const (
	gainSession = "session"
	gainCommand = "command"
)

// recordedCommands are the commands whose --json output an agent reads.
var recordedCommands = []string{"search", "list", "show", "add"}

func gainOff() bool { return strings.EqualFold(os.Getenv(gainOffVariable), "off") }

func (a *app) gainPath() string { return filepath.Join(a.home, ".skilllab", gainFile) }

// recordGain appends one event to the log. It never fails the command that
// called it: any error is dropped.
func (a *app) recordGain(event gainEvent) {
	if a.home == "" || gainOff() {
		return
	}
	event.Time = time.Now().UTC().Truncate(time.Second)
	line, err := json.Marshal(event)
	if err != nil {
		return
	}
	path := a.gainPath()
	if !fileio.Exists(filepath.Dir(path)) {
		return
	}
	trimGainLog(path)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(line, '\n'))
}

// trimGainLog drops the older half of a log that has grown past maxGainLog.
func trimGainLog(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= maxGainLog {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	kept := data[len(data)/2:]
	if newline := bytes.IndexByte(kept, '\n'); newline >= 0 {
		kept = kept[newline+1:]
	}
	_ = fileio.WriteAtomic(path, kept, 0o600)
}

// recordCommandGain records the size of a command's --json output.
func (a *app) recordCommandGain(cmd *cobra.Command, args []string, written int) {
	if !a.json || cmd == nil || cmd.Parent() == nil || cmd.Parent().Parent() != nil || !slices.Contains(recordedCommands, cmd.Name()) {
		return
	}
	event := gainEvent{Event: gainCommand, Command: cmd.Name(), Spent: written, NoResults: a.gainNoResults}
	if cmd.Name() == "show" || cmd.Name() == "add" {
		for _, name := range args {
			if skill.ValidateName(name) == nil {
				event.Skills = append(event.Skills, name)
			}
		}
	}
	a.recordGain(event)
}

// recordSessionGain records what a session start saved: the listings of the
// library skills that this agent doesn't have installed, here or globally.
func (a *app) recordSessionGain(agent string, written int) {
	if a.home == "" || gainOff() {
		return
	}
	machine, err := config.LoadMachine(a.home, target.Agents())
	if err != nil {
		return
	}
	// A link from skl setup --menus puts a skill in the / or $ menu, not in
	// the agent's list of skills, so it doesn't count as installed.
	installed, linked := map[string]bool{}, map[string]bool{}
	folders := []string{target.SkillsPath(a.home, true, agent)}
	if cwd, err := os.Getwd(); err == nil {
		if root, err := config.FindProject(cwd, a.home); err == nil {
			folders = append(folders, target.SkillsPath(root, false, agent))
		}
	}
	for _, folder := range folders {
		found, _ := os.ReadDir(folder)
		for _, entry := range found {
			if target.IsMenuLink(filepath.Join(folder, entry.Name())) {
				linked[entry.Name()] = true
			} else {
				installed[entry.Name()] = true
			}
		}
	}
	seen := map[string]bool{}
	event := gainEvent{Event: gainSession, Agent: agent, Spent: written}
	for _, src := range machine.Sources {
		library, err := index.Load(source.Dir(a.home, src), target.Agents())
		if err != nil {
			continue
		}
		for _, entry := range library.Skills {
			if installed[entry.Name] || seen[entry.Name] {
				continue
			}
			seen[entry.Name] = true
			event.NotLoaded++
			switch {
			case !linked[entry.Name] || agent == target.ClaudeCode:
				// Claude Code hides a linked skill from its list with skillOverrides.
				event.Avoided += len(entry.Name) + len(entry.Description) + listingOverhead
			default:
				// Codex 0.176 and later lists skills by name only, so only the
				// description is avoided. Cursor is counted the same way.
				event.Avoided += len(entry.Description)
			}
		}
	}
	a.recordGain(event)
}

// countingWriter counts what a command prints.
type countingWriter struct {
	w io.Writer
	n int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

type gainRow struct {
	Name    string `json:"name"`
	Runs    int    `json:"runs"`
	Adds    int    `json:"adds,omitempty"`
	Shows   int    `json:"shows,omitempty"`
	Tokens  int    `json:"tokens"`
	Average int    `json:"average_tokens"`
}

type gainReport struct {
	Estimate      bool      `json:"estimate"`
	CharsPerToken int       `json:"chars_per_token"`
	Since         time.Time `json:"since,omitzero"`
	Sessions      int       `json:"sessions"`
	Commands      int       `json:"commands"`
	TokensAvoided int       `json:"tokens_avoided"`
	TokensSpent   int       `json:"tokens_spent"`
	NetSaved      int       `json:"net_saved"`
	NetPercent    float64   `json:"net_percent"`
	NoResults     int       `json:"searches_with_no_results"`
	ByCommand     []gainRow `json:"by_command"`
	BySkill       []gainRow `json:"by_skill"`
	DamagedLines  int       `json:"damaged_lines,omitempty"`
}

func tokens(chars int) int { return (chars + charsPerToken - 1) / charsPerToken }

// summarizeGain adds up the log's events from since on. A line that can't be
// read is counted and skipped.
func summarizeGain(log io.Reader, since time.Time) gainReport {
	report := gainReport{Estimate: true, CharsPerToken: charsPerToken, Since: since, ByCommand: []gainRow{}, BySkill: []gainRow{}}
	commands := map[string]*gainRow{}
	skills := map[string]*gainRow{}
	row := func(rows map[string]*gainRow, name string) *gainRow {
		if rows[name] == nil {
			rows[name] = &gainRow{Name: name}
		}
		return rows[name]
	}
	var avoided, spent int
	scanner := bufio.NewScanner(log)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var event gainEvent
		if json.Unmarshal(line, &event) != nil || event.Time.IsZero() || event.Spent < 0 || event.Avoided < 0 ||
			(event.Event != gainSession && event.Event != gainCommand) {
			report.DamagedLines++
			continue
		}
		if event.Time.Before(since) {
			continue
		}
		spent += event.Spent
		name := "hook session"
		if event.Event == gainSession {
			report.Sessions++
			avoided += event.Avoided
		} else {
			report.Commands++
			name = event.Command
			if event.Command == "search" && event.NoResults {
				report.NoResults++
			}
			for _, skillName := range event.Skills {
				r := row(skills, skillName)
				r.Runs++
				r.Tokens += tokens(event.Spent)
				if event.Command == "add" {
					r.Adds++
				} else {
					r.Shows++
				}
			}
		}
		r := row(commands, name)
		r.Runs++
		r.Tokens += tokens(event.Spent)
	}
	if scanner.Err() != nil {
		report.DamagedLines++
	}
	report.TokensAvoided, report.TokensSpent = tokens(avoided), tokens(spent)
	report.NetSaved = report.TokensAvoided - report.TokensSpent
	if report.TokensAvoided > 0 {
		report.NetPercent = math.Round(1000*float64(report.NetSaved)/float64(report.TokensAvoided)) / 10
	}
	report.ByCommand, report.BySkill = sortedRows(commands), sortedRows(skills)
	return report
}

// sortedRows lists the rows with the most tokens first.
func sortedRows(rows map[string]*gainRow) []gainRow {
	sorted := []gainRow{}
	for _, r := range rows {
		r.Average = r.Tokens / max(r.Runs, 1)
		sorted = append(sorted, *r)
	}
	slices.SortFunc(sorted, func(x, y gainRow) int {
		if x.Tokens != y.Tokens {
			return y.Tokens - x.Tokens
		}
		return strings.Compare(x.Name, y.Name)
	})
	return sorted
}

func (a *app) gainCmd() *cobra.Command {
	var days int
	var by string
	cmd := &cobra.Command{
		Use:   "gain",
		Short: "Estimate how many context tokens skl saved your agents",
		Long: "Estimates how many tokens skl saved by keeping library skills out of your agents' lists\n" +
			"of skills, minus the tokens that its session hook and its --json output cost them.\n\n" +
			"Avoided: the name and description of each library skill that wasn't installed, globally or\n" +
			"in the project, each time a session started. Spent: the session hook's text, and what\n" +
			"search, list, show and add printed with --json. A SKILL.md body loads only when it's used,\n" +
			"with or without skl, so it isn't counted. Tokens are about 4 characters each, so every\n" +
			"figure is an estimate.\n\n" +
			"skl records sizes, counts and skill names in ~/.skilllab/gain.jsonl, and nothing else: no\n" +
			"prompts, search words or skill text, and nothing is sent anywhere. Set SKL_GAIN=off to\n" +
			"stop recording.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if by != "command" && by != "skill" {
				return fmt.Errorf("--by takes command or skill, not %q", by)
			}
			if days < 0 {
				return fmt.Errorf("--days must be 0 or more")
			}
			var since time.Time
			if days > 0 {
				since = time.Now().UTC().AddDate(0, 0, -days)
			}
			data, err := os.ReadFile(a.gainPath())
			if err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("can't read %s: %w", a.shortPath(a.gainPath()), err)
			}
			report := summarizeGain(bytes.NewReader(data), since)
			a.print(report, func() { a.printGain(report, by, days) })
			return nil
		},
	}
	cmd.Flags().IntVar(&days, "days", 0, "only count the last N days (0 counts everything)")
	cmd.Flags().StringVar(&by, "by", "command", "break the figures down by command or by skill")
	return cmd
}

const gainBarWidth = 24

func bar(part, whole, width int) string {
	filled := 0
	if whole > 0 && part > 0 {
		filled = min(width, max(1, int(math.Round(float64(width)*float64(part)/float64(whole)))))
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

// shortCount writes 1234 as 1.2K and 2500000 as 2.5M.
func shortCount(n int) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%s%.1fM", sign, float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%s%.1fK", sign, float64(n)/1_000)
	}
	return fmt.Sprintf("%s%d", sign, n)
}

func (a *app) printGain(r gainReport, by string, days int) {
	period := "since recording started"
	if days > 0 {
		period = fmt.Sprintf("in the last %d days", days)
	}
	a.printf("skl token savings %s (estimates: about %d characters a token)\n", period, r.CharsPerToken)
	a.printf("%s\n", strings.Repeat("═", 60))
	if r.Sessions == 0 && r.Commands == 0 {
		a.printf("Nothing recorded yet. The session hook records each agent session; add it with skl setup --hooks all.\n")
		return
	}
	a.printf("Sessions:        %d\n", r.Sessions)
	a.printf("skl commands:    %d\n", r.Commands)
	a.printf("Tokens avoided:  %-8s skill listings kept out of sessions\n", shortCount(r.TokensAvoided))
	a.printf("Tokens spent:    %-8s session hook text and skl output\n", shortCount(r.TokensSpent))
	a.printf("Net saved:       %-8s (%.1f%% of avoided)\n", shortCount(r.NetSaved), r.NetPercent)
	meter := bar(r.NetSaved, r.TokensAvoided, gainBarWidth)
	switch {
	case r.NetSaved < 0:
		a.printf("Efficiency:      %s  skl cost more than it saved\n", meter)
	default:
		a.printf("Efficiency:      %s  %.1f%%\n", meter, r.NetPercent)
	}
	if r.NoResults > 0 {
		a.printf("Searches with no results: %d\n", r.NoResults)
	}
	rows, label := r.ByCommand, "Command"
	if by == "skill" {
		rows, label = r.BySkill, "Skill"
	}
	a.printf("\nBy %s (tokens spent)\n", strings.ToLower(label))
	if len(rows) == 0 {
		a.printf("  No skill was added or shown with --json yet.\n")
	} else {
		top := rows[0].Tokens
		if by == "skill" {
			a.printf("  %-24s %5s %5s %8s  %s\n", label, "Adds", "Shows", "Tokens", "Impact")
		} else {
			a.printf("  %-24s %5s %8s %6s  %s\n", label, "Runs", "Tokens", "Avg", "Impact")
		}
		for _, row := range rows {
			name := withoutControlCharacters(row.Name)
			if len(name) > 24 {
				name = name[:23] + "…"
			}
			if by == "skill" {
				a.printf("  %-24s %5d %5d %8s  %s\n", name, row.Adds, row.Shows, shortCount(row.Tokens), bar(row.Tokens, top, 10))
			} else {
				a.printf("  %-24s %5d %8s %6s  %s\n", name, row.Runs, shortCount(row.Tokens), shortCount(row.Average), bar(row.Tokens, top, 10))
			}
		}
	}
	if r.DamagedLines > 0 {
		a.printf("\nSkipped %d line(s) of ~/.skilllab/%s that couldn't be read.\n", r.DamagedLines, gainFile)
	}
}

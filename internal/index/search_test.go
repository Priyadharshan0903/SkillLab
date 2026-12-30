package index

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

func loadLibrary(t testing.TB, repo string) []Entry {
	t.Helper()
	folders, err := os.ReadDir(filepath.Join(repo, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []Entry
	for _, folder := range folders {
		loaded, err := skill.Load(filepath.Join(repo, "skills", folder.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var entry Entry
		entry.Describe(loaded, agents)
		entry.Text = loaded.Text
		entries = append(entries, entry)
	}
	return entries
}

func describe(results []Result) string {
	if len(results) == 0 {
		return "-"
	}
	var names []string
	for _, r := range results {
		name := r.Name
		if r.Match == WeakMatch {
			name += "?"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

// TestSearchCases runs every search in testdata/search/cases.txt against the
// sample library next to it.
func TestSearchCases(t *testing.T) {
	entries := loadLibrary(t, filepath.Join("testdata", "search", "library"))
	cases := readSearchCases(t)
	for _, c := range cases {
		if got := describe(Search(entries, c.query)); got != c.want {
			t.Errorf("search %q = %s, want %s", c.query, got, c.want)
		}
	}
	if len(cases) < 30 {
		t.Fatalf("only %d cases", len(cases))
	}
}

// TestSearchIssueExamples checks the three searches from issue #13.
func TestSearchIssueExamples(t *testing.T) {
	entries := []Entry{
		{Name: "rust-review", Description: "Review Rust code.", Tags: []string{"rust"}},
		{Name: "release-notes", Description: "Write release notes.", Text: "Notes users can trust."},
		{Name: "api-docs", Description: "API reference docs.", Text: "Build the pages."},
	}
	for query, want := range map[string]string{
		"rust":             "rust-review",
		"ui":               "-",
		"make a flowchart": "-",
	} {
		if got := describe(Search(entries, query)); got != want {
			t.Errorf("search %q = %s, want %s", query, got, want)
		}
	}
}

func TestSearchLabels(t *testing.T) {
	entries := []Entry{
		{Name: "a", Description: "Draw diagrams."},
		{Name: "b", Description: "Something else.", Text: "It can draw a diagram too."},
	}
	if got := describe(Search(entries, "diagram")); got != "a" {
		t.Errorf("strong match should hide weak ones, got %s", got)
	}
	if got := describe(Search(entries[1:], "diagram")); got != "b?" {
		t.Errorf("body-only match should be weak, got %s", got)
	}
}

func TestSearchOnlyStopWords(t *testing.T) {
	entries := []Entry{{Name: "how-to", Description: "How to write a how-to guide."}}
	if got := describe(Search(entries, "how to")); got != "how-to" {
		t.Errorf("a search of only common words should still match, got %s", got)
	}
}

func TestStem(t *testing.T) {
	for _, group := range [][]string{
		{"diagram", "diagrams"},
		{"release", "releases", "released", "releasing"},
		{"debug", "debugging", "debugged"},
		{"query", "queries"},
		{"match", "matches", "matching"},
		{"install", "installing"},
	} {
		for _, word := range group[1:] {
			if stem(word) != stem(group[0]) {
				t.Errorf("stem(%q) = %q, want %q like %q", word, stem(word), stem(group[0]), group[0])
			}
		}
	}
	if stem("rust") == stem("trust") || stem("note") == stem("not") {
		t.Error("different words share a stem")
	}
}

func generatedEntries(count int) []Entry {
	words := strings.Fields("alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu")
	entries := make([]Entry, count)
	for i := range entries {
		var body []string
		for j := range 300 {
			body = append(body, words[(i*7+j*13)%len(words)])
		}
		entries[i] = Entry{
			Name:        words[i%len(words)] + "-" + words[(i/len(words))%len(words)],
			Description: strings.Join(body[:8], " "),
			Tags:        []string{words[(i*3)%len(words)]},
			Text:        strings.Join(body, " "),
		}
	}
	return entries
}

func BenchmarkSearch(b *testing.B) {
	for _, count := range []int{100, 1000} {
		entries := generatedEntries(count)
		for _, query := range []string{"kilo", "make a flowchart", "kilp"} {
			b.Run(strings.ReplaceAll(query, " ", "_")+"/"+strconv.Itoa(count), func(b *testing.B) {
				for b.Loop() {
					Search(entries, query)
				}
			})
		}
	}
}

// TestOtherFormsOfAWordMatch covers issue #39: the stemmer joins words from
// the same root, not only plurals and -ing or -ed endings.
func TestOtherFormsOfAWordMatch(t *testing.T) {
	entries := []Entry{
		{Name: "a11y-audit", Description: "Audit web pages for accessibility."},
		{Name: "i18n-setup", Description: "Prepare an app for localization."},
		{Name: "release-deploy", Description: "Deploy a release to production."},
	}
	for query, want := range map[string]string{
		"accessible":  "a11y-audit",
		"localize":    "i18n-setup",
		"deployments": "release-deploy",
	} {
		if got := describe(Search(entries, query)); got != want {
			t.Errorf("search %q = %s, want %s", query, got, want)
		}
	}
}

// TestKeywordsAreSearched covers issue #38: a skill's own keywords find it as
// a strong match, ahead of a skill that has the word only in its text.
func TestKeywordsAreSearched(t *testing.T) {
	entries := []Entry{
		{Name: "presentation-decks", Description: "Build presentation decks as PowerPoint files.", Keywords: []string{"ppt", "slides", "deck"}},
		{Name: "meeting-notes", Description: "Take notes in meetings.", Text: "Paste the ppt link at the top."},
		{Name: "excel-sheets", Description: "Build spreadsheets with formulas.", Keywords: []string{"xls"}},
	}
	for query, want := range map[string]string{
		"ppt":         "presentation-decks",
		"slides":      "presentation-decks",
		"xls":         "excel-sheets",
		"meeting ppt": "meeting-notes",
	} {
		if got := describe(Search(entries, query)); got != want {
			t.Errorf("search %q = %s, want %s", query, got, want)
		}
	}
}

// TestPoorMatchesAreWeak covers issue #36: a short typo match and a skill that
// has fewer than half of the search's words are not strong matches.
func TestPoorMatchesAreWeak(t *testing.T) {
	entries := []Entry{
		{Name: "react-components", Description: "Build accessible React components with hooks.", Tags: []string{"react"}},
		{Name: "helm-charts", Description: "Package applications as Helm charts.", Tags: []string{"helm", "kubernetes"}},
		{Name: "terraform-plan", Description: "Review a Terraform plan before it is applied."},
	}
	for query, want := range map[string]string{
		"book a flight":             "-",
		"kubernetes network policy": "helm-charts?",
		"kubernetes helm":           "helm-charts",
		"terrafrom":                 "terraform-plan",
		"hooks":                     "react-components",
	} {
		if got := describe(Search(entries, query)); got != want {
			t.Errorf("search %q = %s, want %s", query, got, want)
		}
	}
}

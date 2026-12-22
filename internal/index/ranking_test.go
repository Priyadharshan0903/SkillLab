package index

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type searchCase struct{ query, want string }

func readSearchCases(t testing.TB) []searchCase {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", "search", "cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var cases []searchCase
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		query, want, ok := strings.Cut(line, "=>")
		if !ok {
			t.Fatalf("no => in %q", line)
		}
		cases = append(cases, searchCase{strings.TrimSpace(query), strings.Join(strings.Fields(want), " ")})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return cases
}

// TestRankingSettingsMatter changes one BM25F setting at a time and checks that
// some search in cases.txt then gives a different answer. If a change passes,
// the cases no longer guard that setting, which is what issue #28 found.
func TestRankingSettingsMatter(t *testing.T) {
	entries := loadLibrary(t, filepath.Join("testdata", "search", "library"))
	cases := readSearchCases(t)
	weights, norms, rare := fieldWeights, fieldLengthNorm, rarity
	restore := func() { fieldWeights, fieldLengthNorm, rarity = weights, norms, rare }
	t.Cleanup(restore)

	changes := []struct {
		name  string
		apply func()
	}{
		{"all field weights equal", func() { fieldWeights = [fieldCount]float64{1, 1, 1, 1, 1} }},
		{"name weight 1", func() { fieldWeights[nameField] = 1 }},
		{"no length adjustment", func() { fieldLengthNorm = [fieldCount]float64{} }},
		{"no rarity weighting", func() { rarity = func(int, int) float64 { return 1 } }},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			defer restore()
			change.apply()
			var changed []string
			for _, c := range cases {
				if got := describe(Search(entries, c.query)); got != c.want {
					changed = append(changed, c.query+" => "+got)
				}
			}
			if len(changed) == 0 {
				t.Errorf("no search in cases.txt changed, so this setting isn't tested")
			} else {
				t.Logf("%d searches changed, e.g. %s", len(changed), changed[0])
			}
		})
	}
}

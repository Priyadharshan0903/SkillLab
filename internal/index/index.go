// Package index builds, reads and searches a skills repo's index.json.
package index

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

// FileName is the generated index at the root of a skills repo.
const FileName = "index.json"

const version = 1

type Index struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	Skills      []Entry   `json:"skills"`
}

type Entry struct {
	Text        string   `json:"-"` // SKILL.md, loaded only for search
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Triggers    []string `json:"triggers,omitempty"`
	Agents      []string `json:"agents"`
	Path        string   `json:"path"`
	Hash        string   `json:"hash"`
}

// Build reads every skill under repo/skills. It reports all broken skills at
// once rather than stopping at the first.
func Build(repo string, knownAgents []string) (*Index, error) {
	idx := &Index{Version: version, GeneratedAt: time.Now().UTC().Truncate(time.Second), Skills: []Entry{}}
	dirs, err := os.ReadDir(filepath.Join(repo, "skills"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s has no skills/ folder", repo)
	} else if err != nil {
		return nil, err
	}
	var problems []error
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		e, err := entry(filepath.Join(repo, "skills", d.Name()), knownAgents)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		idx.Skills = append(idx.Skills, *e)
	}
	return idx, errors.Join(problems...)
}

func entry(dir string, knownAgents []string) (*Entry, error) {
	s, err := skill.Load(dir)
	if err != nil {
		return nil, err
	}
	for _, a := range s.Agents {
		if !slices.Contains(knownAgents, a) {
			return nil, fmt.Errorf("%s: unknown agent %q (known: %s)", s.Name, a, strings.Join(knownAgents, ", "))
		}
	}
	hash, err := skill.Hash(dir)
	if err != nil {
		return nil, err
	}
	agents := s.Agents
	if len(agents) == 0 {
		agents = knownAgents
	}
	return &Entry{
		Name:        s.Name,
		Description: s.Description,
		Tags:        append([]string{}, s.Tags...),
		Triggers:    s.Triggers,
		Agents:      agents,
		Path:        "skills/" + s.Name,
		Hash:        hash,
	}, nil
}

// Load reads repo/index.json. A repo without one is indexed in memory, and a
// brand new repo has no skills.
func Load(repo string, knownAgents []string) (*Index, error) {
	var idx Index
	err := config.ReadJSON(filepath.Join(repo, FileName), &idx, false)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(repo, "skills")); errors.Is(err, fs.ErrNotExist) {
			return &Index{Version: version, Skills: []Entry{}}, nil
		}
		return Build(repo, knownAgents)
	} else if err != nil {
		return nil, err
	}
	if idx.Version != version {
		return nil, fmt.Errorf("%s has version %d, but this skl reads version %d; run: brew upgrade skl", filepath.Join(repo, FileName), idx.Version, version)
	}
	return &idx, nil
}

// Save writes repo/index.json and reports whether it changed. When the skills
// are the same it leaves the file alone, so re-indexing makes no git diff.
func Save(repo string, idx *Index) (bool, error) {
	path := filepath.Join(repo, FileName)
	var old Index
	if err := config.ReadJSON(path, &old, false); err == nil && old.Version == idx.Version && reflect.DeepEqual(old.Skills, idx.Skills) {
		return false, nil
	}
	return true, config.WriteJSON(path, idx)
}

// Search returns the items matching every word, best first. If none match every
// word, it returns those matching at least one. entry gets an item's metadata.
func Search[T any](items []T, entry func(T) Entry, words []string) []T {
	type hit struct {
		item           T
		matched, score int
	}
	words = strings.Fields(strings.ToLower(strings.Join(words, " ")))
	query := strings.Join(words, " ")
	var hits []hit
	best := 0
	for _, item := range items {
		e, h := entry(item), hit{item: item}
		name, desc, tags := strings.ToLower(e.Name), strings.ToLower(e.Description), strings.ToLower(strings.Join(e.Tags, "\n"))
		// An explicit phrase beats incidental matches, even in the skill name.
		if slices.ContainsFunc(e.Triggers, func(t string) bool {
			return strings.EqualFold(strings.Join(strings.Fields(t), " "), query)
		}) {
			h.score = 32 * len(words)
		}
		triggers := strings.ToLower(strings.Join(e.Triggers, "\n"))
		body := strings.ToLower(e.Text)
		tokens := strings.FieldsFunc(name+" "+triggers+" "+tags+" "+desc+" "+body, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		for _, w := range words {
			score := 0
			switch {
			case name == w:
				score = 32
			case strings.Contains(name, w):
				score = 16
			case strings.Contains(triggers, w):
				score = 12
			case strings.Contains(tags, w):
				score = 8
			case strings.Contains(desc, w):
				score = 4
			case strings.Contains(body, w):
				score = 2
			default:
				for _, token := range tokens {
					if aliases[w] == token || closeWord(w, token) {
						score = 1
						break
					}
				}
			}
			if score > 0 {
				h.matched++
				h.score += score
			}
		}
		if h.matched > 0 {
			hits = append(hits, h)
			best = max(best, h.matched)
		}
	}
	if best == len(words) {
		hits = slices.DeleteFunc(hits, func(h hit) bool { return h.matched < best })
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.matched != b.matched {
			return b.matched - a.matched
		}
		return b.score - a.score
	})
	out := make([]T, len(hits))
	for i, h := range hits {
		out[i] = h.item
	}
	return out
}

var aliases = map[string]string{"k8s": "kubernetes", "kubernetes": "k8s", "js": "javascript", "javascript": "js", "golang": "go", "go": "golang"}

// closeWord accepts one insertion, deletion, replacement or adjacent swap.
// Short words produce too many unrelated hits.
func closeWord(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 4 || len(a) < 4 {
		return false
	}
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 4 || len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if i == len(x) {
		return true
	}
	if len(x) < len(y) {
		return slices.Equal(x[i:], y[i+1:])
	}
	return slices.Equal(x[i+1:], y[i+1:]) || (i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:]))
}

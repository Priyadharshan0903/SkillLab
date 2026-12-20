package index

import (
	"slices"
	"strings"
	"unicode"
)

const (
	exactNameScore     = 32
	partialNameScore   = 16
	triggerScore       = 12
	tagScore           = 8
	descriptionScore   = 4
	bodyScore          = 2
	similarWordScore   = 1
	wholeTriggerScore  = 32
	minTypoCheckLength = 4
)

var aliases = map[string]string{
	"k8s": "kubernetes", "kubernetes": "k8s",
	"js": "javascript", "javascript": "js",
	"golang": "go", "go": "golang",
}

type match struct {
	entry        Entry
	matchedWords int
	score        int
}

func Search(entries []Entry, query string) []Entry {
	words := strings.Fields(strings.ToLower(query))
	var matches []match
	mostMatchedWords := 0
	for _, entry := range entries {
		found := matchEntry(entry, words)
		if found.matchedWords > 0 {
			matches = append(matches, found)
			mostMatchedWords = max(mostMatchedWords, found.matchedWords)
		}
	}
	if mostMatchedWords == len(words) {
		matches = slices.DeleteFunc(matches, func(m match) bool { return m.matchedWords < len(words) })
	}
	slices.SortStableFunc(matches, func(a, b match) int {
		if a.matchedWords != b.matchedWords {
			return b.matchedWords - a.matchedWords
		}
		return b.score - a.score
	})
	results := make([]Entry, len(matches))
	for i, found := range matches {
		results[i] = found.entry
	}
	return results
}

func matchEntry(entry Entry, words []string) match {
	found := match{entry: entry}
	if hasWholeTrigger(entry.Triggers, words) {
		found.score = wholeTriggerScore * len(words)
	}
	text := newSearchableText(entry)
	for _, word := range words {
		if score := text.score(word); score > 0 {
			found.matchedWords++
			found.score += score
		}
	}
	return found
}

func hasWholeTrigger(triggers, words []string) bool {
	return slices.ContainsFunc(triggers, func(trigger string) bool {
		return strings.EqualFold(strings.Join(strings.Fields(trigger), " "), strings.Join(words, " "))
	})
}

type searchableText struct {
	name, triggers, tags, description, body string
	allWords                                []string
}

func newSearchableText(entry Entry) searchableText {
	text := searchableText{
		name:        strings.ToLower(entry.Name),
		triggers:    strings.ToLower(strings.Join(entry.Triggers, "\n")),
		tags:        strings.ToLower(strings.Join(entry.Tags, "\n")),
		description: strings.ToLower(entry.Description),
		body:        strings.ToLower(entry.Text),
	}
	everything := strings.Join([]string{text.name, text.triggers, text.tags, text.description, text.body}, " ")
	text.allWords = strings.FieldsFunc(everything, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return text
}

func (t searchableText) score(word string) int {
	switch {
	case t.name == word:
		return exactNameScore
	case strings.Contains(t.name, word):
		return partialNameScore
	case strings.Contains(t.triggers, word):
		return triggerScore
	case strings.Contains(t.tags, word):
		return tagScore
	case strings.Contains(t.description, word):
		return descriptionScore
	case strings.Contains(t.body, word):
		return bodyScore
	case slices.ContainsFunc(t.allWords, func(other string) bool { return aliases[word] == other || isOneTypoApart(word, other) }):
		return similarWordScore
	}
	return 0
}

func isOneTypoApart(first, second string) bool {
	shorter, longer := []rune(first), []rune(second)
	if len(shorter) > len(longer) {
		shorter, longer = longer, shorter
	}
	if len(shorter) < minTypoCheckLength || len(longer)-len(shorter) > 1 {
		return false
	}
	i := 0
	for i < len(shorter) && shorter[i] == longer[i] {
		i++
	}
	if i == len(shorter) {
		return true
	}
	if len(shorter) < len(longer) {
		return slices.Equal(shorter[i:], longer[i+1:])
	}
	oneLetterDiffers := slices.Equal(shorter[i+1:], longer[i+1:])
	lettersSwapped := i+1 < len(shorter) && shorter[i] == longer[i+1] && shorter[i+1] == longer[i] && slices.Equal(shorter[i+2:], longer[i+2:])
	return oneLetterDiffers || lettersSwapped
}

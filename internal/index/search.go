package index

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match labels say how far a result can be trusted.
const (
	// StrongMatch means the name, a trigger, a tag or the description uses the search words.
	StrongMatch = "strong"
	// WeakMatch means only the SKILL.md text uses them.
	WeakMatch = "weak"
)

// Result is a skill found by Search.
type Result struct {
	Entry
	Match string
}

type field int

const (
	nameField field = iota
	triggersField
	tagsField
	keywordsField
	descriptionField
	bodyField
	fieldCount
)

// BM25F settings. A word in the name counts most and a word in the body least.
// Longer fields are adjusted for length, so a long SKILL.md doesn't win just by
// repeating a word.
var (
	fieldWeights    = [fieldCount]float64{10, 6, 4, 3.5, 3, 1}
	fieldLengthNorm = [fieldCount]float64{0, 0.3, 0, 0.3, 0.5, 0.75}
)

// rarity is how much a word counts: less when many skills have it. It is a
// variable so that tests can check that the ranking depends on it.
var rarity = func(skills, found int) float64 {
	return math.Log(1 + (float64(skills-found)+0.5)/(float64(found)+0.5))
}

const (
	saturation         = 1.2
	aliasWeight        = 0.8
	typoWeight         = 0.5
	minTypoCheckLength = 5
)

var aliases = groupsToAliases([][]string{
	{"k8s", "kubernetes"},
	{"js", "javascript"},
	{"ts", "typescript"},
	{"py", "python"},
	{"go", "golang"},
	{"pg", "postgres", "postgresql"},
	{"db", "database"},
	{"tf", "terraform"},
	{"gh", "github"},
	{"md", "markdown"},
	{"yml", "yaml"},
	{"doc", "documentation"},
	{"repo", "repository"},
	{"config", "configuration"},
	{"auth", "authentication"},
	{"env", "environment"},
	{"img", "image"},
})

// stopWords are left out of a search unless the search has nothing else.
var stopWords = setOf(
	"a", "an", "the", "and", "or", "of", "to", "in", "on", "for", "with", "by", "at", "from", "as", "into", "about", "over",
	"is", "are", "was", "be", "been", "it", "its", "this", "that", "these", "those", "there", "here",
	"i", "me", "my", "we", "our", "you", "your", "they", "them", "their",
	"can", "could", "would", "should", "will", "shall", "may", "might", "must",
	"do", "does", "did", "how", "what", "which", "who", "why", "when", "where",
	"make", "create", "write", "help", "want", "need", "please", "get", "give", "use", "using", "let", "just", "like",
	"some", "any", "all", "more", "most", "very", "so", "if", "then", "than", "not", "no",
)

type token struct{ raw, stem string }

// document holds a skill's words, counted by stem in each field, so that a
// search looks each word up instead of scanning the text.
type document struct {
	entry  Entry
	length [fieldCount]int
	counts [fieldCount]map[string]int
}

type term struct {
	token
	aliases []string
}

type hit struct {
	entry        Entry
	wholeTrigger bool
	strong       bool
	matchedTerms int
	score        float64
}

// Search ranks skills with BM25F over their name, triggers, tags, keywords,
// description and SKILL.md text. Common words are ignored, and words match
// whole, allowing for plurals and -ing or -ed endings. Aliases such as k8s
// count, and so do one-letter typos of words that no skill uses. When any result
// is a strong match, weak ones are left out. An empty result means no skill fits.
func Search(entries []Entry, query string) []Result {
	terms := queryTerms(query)
	docs := make([]document, len(entries))
	vocabulary := map[string]string{}
	var totalLength [fieldCount]int
	for i, entry := range entries {
		docs[i] = newDocument(entry, vocabulary)
		for f := range fieldCount {
			totalLength[f] += docs[i].length[f]
		}
	}
	var averageLength [fieldCount]float64
	if len(docs) > 0 {
		for f := range fieldCount {
			averageLength[f] = float64(totalLength[f]) / float64(len(docs))
		}
	}

	hits := make([]hit, len(docs))
	for i, doc := range docs {
		whole := hasWholeTrigger(doc.entry.Triggers, query)
		hits[i] = hit{entry: doc.entry, wholeTrigger: whole, strong: whole}
	}
	frequencies := make([][fieldCount]float64, len(docs))
	for _, t := range terms {
		found := 0
		for i, doc := range docs {
			if frequencies[i] = doc.frequencies(t); hasAny(frequencies[i]) {
				found++
			}
		}
		if found == 0 && t.canBeTypo() {
			similar := similarStems(t, vocabulary)
			for i, doc := range docs {
				if frequencies[i] = doc.typoFrequencies(similar); hasAny(frequencies[i]) {
					found++
				}
			}
		}
		if found == 0 {
			continue
		}
		idf := rarity(len(docs), found)
		for i, doc := range docs {
			weighted := 0.0
			for f := range fieldCount {
				if frequencies[i][f] == 0 {
					continue
				}
				norm := 1.0
				if averageLength[f] > 0 {
					norm = 1 - fieldLengthNorm[f] + fieldLengthNorm[f]*float64(doc.length[f])/averageLength[f]
				}
				weighted += fieldWeights[f] * frequencies[i][f] / norm
				if f != bodyField {
					hits[i].strong = true
				}
			}
			if weighted > 0 {
				hits[i].matchedTerms++
				hits[i].score += idf * weighted / (saturation + weighted)
			}
		}
	}
	return selectResults(hits, len(terms))
}

// selectResults keeps the skills that match every word when there are any,
// then the strong matches among them when there are any, and puts exact trigger
// phrases first. Coverage comes first so that a skill whose text has every word
// beats one whose description has only one of them.
func selectResults(hits []hit, termCount int) []Result {
	hits = slices.DeleteFunc(hits, func(h hit) bool { return h.matchedTerms == 0 && !h.wholeTrigger })
	coversAll := func(h hit) bool { return h.wholeTrigger || h.matchedTerms == termCount }
	if slices.ContainsFunc(hits, coversAll) {
		hits = slices.DeleteFunc(hits, func(h hit) bool { return !coversAll(h) })
	} else if termCount >= 2 {
		// No skill has every word. One that has fewer than half of them isn't
		// a strong match, however well it scores on those.
		for i := range hits {
			if hits[i].matchedTerms*2 < termCount {
				hits[i].strong = false
			}
		}
	}
	if slices.ContainsFunc(hits, func(h hit) bool { return h.strong }) {
		hits = slices.DeleteFunc(hits, func(h hit) bool { return !h.strong })
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.wholeTrigger != b.wholeTrigger {
			if a.wholeTrigger {
				return -1
			}
			return 1
		}
		if a.matchedTerms != b.matchedTerms {
			return b.matchedTerms - a.matchedTerms
		}
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	results := make([]Result, len(hits))
	for i, h := range hits {
		results[i] = Result{Entry: h.entry, Match: WeakMatch}
		if h.strong {
			results[i].Match = StrongMatch
		}
	}
	return results
}

func queryTerms(query string) []term {
	tokens := tokenize(query)
	kept := slices.DeleteFunc(slices.Clone(tokens), func(t token) bool { return stopWords[t.raw] })
	if len(kept) == 0 {
		kept = tokens
	}
	var terms []term
	seen := map[string]bool{}
	for _, t := range kept {
		if seen[t.stem] {
			continue
		}
		seen[t.stem] = true
		found := term{token: t}
		for _, alias := range append(slices.Clone(aliases[t.raw]), aliases[t.stem]...) {
			found.aliases = append(found.aliases, stem(alias))
		}
		terms = append(terms, found)
	}
	return terms
}

func (t term) canBeTypo() bool {
	return len([]rune(t.raw)) >= minTypoCheckLength
}

// newDocument counts the words of a skill. vocabulary maps every word seen so
// far to its stem, so each distinct word is stemmed once and typos can be
// checked against distinct words only.
func newDocument(entry Entry, vocabulary map[string]string) document {
	doc := document{entry: entry}
	texts := [fieldCount]string{entry.Name, strings.Join(entry.Triggers, "\n"), strings.Join(entry.Tags, "\n"), strings.Join(entry.Keywords, "\n"), entry.Description, entry.Text}
	for f, text := range texts {
		doc.counts[f] = map[string]int{}
		eachWord(text, func(word string) {
			stemmed, ok := vocabulary[word]
			if !ok {
				stemmed = stem(word)
				vocabulary[word] = stemmed
			}
			doc.length[f]++
			doc.counts[f][stemmed]++
		})
	}
	return doc
}

// frequencies counts, in each field, the words that match t: the word itself
// if the skill has it, otherwise its aliases.
func (d document) frequencies(t term) [fieldCount]float64 {
	var counts [fieldCount]float64
	d.add(&counts, t.stem, 1)
	if hasAny(counts) {
		return counts
	}
	for _, alias := range t.aliases {
		d.add(&counts, alias, aliasWeight)
	}
	return counts
}

// typoFrequencies counts the words whose stem is in similar.
func (d document) typoFrequencies(similar []string) [fieldCount]float64 {
	var counts [fieldCount]float64
	for _, stemmed := range similar {
		d.add(&counts, stemmed, typoWeight)
	}
	return counts
}

func (d document) add(counts *[fieldCount]float64, stemmed string, weight float64) {
	for f := range fieldCount {
		counts[f] += float64(d.counts[f][stemmed]) * weight
	}
}

// similarStems lists the stems of words one typo away from t.
func similarStems(t term, vocabulary map[string]string) []string {
	var similar []string
	for word, stemmed := range vocabulary {
		if isOneTypoApart(t.raw, word) || isOneTypoApart(t.stem, stemmed) {
			similar = append(similar, stemmed)
		}
	}
	slices.Sort(similar)
	return slices.Compact(similar)
}

func hasAny(counts [fieldCount]float64) bool {
	return slices.ContainsFunc(counts[:], func(c float64) bool { return c > 0 })
}

func hasWholeTrigger(triggers []string, query string) bool {
	wanted := strings.Join(strings.Fields(query), " ")
	return slices.ContainsFunc(triggers, func(trigger string) bool {
		return strings.EqualFold(strings.Join(strings.Fields(trigger), " "), wanted)
	})
}

func tokenize(text string) []token {
	var tokens []token
	eachWord(text, func(word string) { tokens = append(tokens, token{raw: word, stem: stem(word)}) })
	return tokens
}

// eachWord calls fn with each run of letters and digits in text, in lower case.
func eachWord(text string, fn func(string)) {
	start, ascii, upper := -1, true, false
	emit := func(end int) {
		word := text[start:end]
		if !ascii || upper {
			word = strings.ToLower(word)
		}
		fn(word)
		start, ascii, upper = -1, true, false
	}
	for i := 0; i < len(text); {
		r, size := rune(text[i]), 1
		var isWord bool
		if r < utf8.RuneSelf {
			isWord = 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
		} else {
			r, size = utf8.DecodeRuneInString(text[i:])
			isWord = unicode.IsLetter(r) || unicode.IsDigit(r)
		}
		switch {
		case isWord && start < 0:
			start = i
			fallthrough
		case isWord:
			ascii = ascii && r < utf8.RuneSelf
			upper = upper || 'A' <= r && r <= 'Z'
		case start >= 0:
			emit(i)
		}
		i += size
	}
	if start >= 0 {
		emit(len(text))
	}
}

// stem removes plural, -ing and -ed endings and a final e, so that diagram and
// diagrams, or release, releases and released, match each other. It is
// deliberately simple: search words go through the same steps, so a stem only
// has to be consistent, not a real word.
func stem(word string) string {
	if len([]rune(word)) <= 3 || strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }) {
		return word
	}
	switch {
	case strings.HasSuffix(word, "ies") && len(word) > 4:
		word = strings.TrimSuffix(word, "ies") + "y"
	case strings.HasSuffix(word, "ss"), strings.HasSuffix(word, "us"), strings.HasSuffix(word, "is"):
	case strings.HasSuffix(word, "s"):
		word = strings.TrimSuffix(word, "s")
	}
	for _, ending := range []string{"ing", "ed"} {
		if rest, ok := strings.CutSuffix(word, ending); ok && len(rest) >= 4 {
			word = undouble(rest)
			break
		}
	}
	if rest, ok := strings.CutSuffix(word, "e"); ok && len(rest) >= 4 {
		word = rest
	}
	return word
}

// undouble turns debugg into debug and runn into run, but keeps install.
func undouble(word string) string {
	n := len(word)
	if n >= 2 && word[n-1] == word[n-2] && !strings.ContainsRune("aeioulsz", rune(word[n-1])) {
		return word[:n-1]
	}
	return word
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

func groupsToAliases(groups [][]string) map[string][]string {
	result := map[string][]string{}
	for _, group := range groups {
		for _, word := range group {
			for _, other := range group {
				if other != word {
					result[word] = append(result[word], other)
				}
			}
		}
	}
	return result
}

func setOf(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}

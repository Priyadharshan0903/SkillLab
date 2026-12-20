package agentcfg

import (
	"errors"
	"strings"
)

const (
	noteStart = "<!-- skl:begin"
	noteEnd   = "<!-- skl:end -->"
)

func SetNote(text, note string) (string, error) {
	note = strings.TrimSpace(note)
	if !strings.HasPrefix(note, noteStart) || !strings.HasSuffix(note, noteEnd) {
		return text, errors.New("the skl block must start and end with its markers")
	}
	before, after, found, err := splitAroundNote(text)
	if err != nil {
		return text, err
	}
	if found {
		return before + note + after, nil
	}
	if text = strings.TrimRight(text, "\n"); text != "" {
		text += "\n\n"
	}
	return text + note + "\n", nil
}

func RemoveNote(text string) (string, error) {
	before, after, found, err := splitAroundNote(text)
	if err != nil || !found {
		return text, err
	}
	before, after = strings.TrimRight(before, "\n"), strings.TrimLeft(after, "\n")
	switch {
	case before == "":
		return after, nil
	case after == "":
		return before + "\n", nil
	}
	return before + "\n\n" + after, nil
}

func HasNote(text string) bool {
	_, _, found, err := splitAroundNote(text)
	return err == nil && found
}

func splitAroundNote(text string) (before, after string, found bool, err error) {
	before, rest, hasStart := strings.Cut(text, noteStart)
	if !hasStart {
		if strings.Contains(text, noteEnd) {
			return "", "", false, errors.New("found an skl end marker with no start; fix or delete it by hand")
		}
		return text, "", false, nil
	}
	_, after, hasEnd := strings.Cut(rest, noteEnd)
	if !hasEnd {
		return "", "", false, errors.New("found an skl start marker with no end; fix or delete it by hand")
	}
	return before, after, true, nil
}

package agentcfg

import (
	"fmt"
	"regexp"
	"strings"
)

// SessionHookFile is an agent's config file that can hold skl's session hook.
type SessionHookFile interface {
	SetSessionHook(data []byte) ([]byte, error)
	RemoveSessionHook(data []byte) ([]byte, error)
	HasSessionHook(data []byte) bool
}

const (
	tomlStart = "# skl:begin"
	tomlEnd   = "# skl:end"
)

// TOMLHookFile is an agent's TOML config with a [[hooks]] list, such as Kimi
// Code's config.toml. skl edits only its own block between two comment
// markers and leaves the rest of the file, comments included, as it was.
type TOMLHookFile struct {
	name    string
	event   string
	command string
}

// KimiConfig is Kimi Code CLI's config.toml.
var KimiConfig = TOMLHookFile{name: "config.toml", event: "SessionStart", command: quietCommand(hookSignature + " --agent kimi")}

var (
	topLevelHooksKey = regexp.MustCompile(`^(hooks|"hooks"|'hooks')\s*[=.]`)
	hooksTable       = regexp.MustCompile(`^\[\s*(hooks|"hooks"|'hooks')\s*[\].]`)
)

func (f TOMLHookFile) block() string {
	return tomlStart + " session hook added by skl setup; skl setup --uninstall removes it\n" +
		"[[hooks]]\n" +
		"event = " + tomlString(f.event) + "\n" +
		"command = " + tomlString(f.command) + "\n" +
		tomlEnd
}

func tomlString(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

func (f TOMLHookFile) SetSessionHook(data []byte) ([]byte, error) {
	before, after, found, err := f.split(string(data))
	if err != nil {
		return nil, err
	}
	if err := f.checkHooksAreAList(before + after); err != nil {
		return nil, err
	}
	if found {
		return []byte(before + f.block() + after), nil
	}
	text := strings.TrimRight(before, "\n")
	if text != "" {
		text += "\n\n"
	}
	return []byte(text + f.block() + "\n"), nil
}

func (f TOMLHookFile) RemoveSessionHook(data []byte) ([]byte, error) {
	before, after, found, err := f.split(string(data))
	if err != nil || !found {
		return data, err
	}
	before, after = strings.TrimRight(before, "\n"), strings.TrimLeft(after, "\n")
	switch {
	case before == "":
		return []byte(after), nil
	case after == "":
		return []byte(before + "\n"), nil
	}
	return []byte(before + "\n\n" + after), nil
}

func (f TOMLHookFile) HasSessionHook(data []byte) bool {
	text := string(data)
	before, after, found, err := f.split(text)
	if err != nil || !found {
		return false
	}
	block := text[len(before) : len(text)-len(after)]
	return strings.Contains(block, hookSignature)
}

// split cuts the file around skl's block, from the start marker's line to the
// end of the end marker's line.
func (f TOMLHookFile) split(text string) (before, after string, found bool, err error) {
	start, end := -1, -1
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, tomlStart):
			if start >= 0 {
				return "", "", false, fmt.Errorf("%s has two skl start markers; fix or delete them by hand, so skl left it alone", f.name)
			}
			start = offset
		case trimmed == tomlEnd:
			if start < 0 || end >= 0 {
				return "", "", false, fmt.Errorf("%s has an skl end marker with no start; fix or delete it by hand, so skl left it alone", f.name)
			}
			end = offset + len(strings.TrimRight(line, "\r\n"))
		}
		offset += len(line)
	}
	switch {
	case start < 0:
		return text, "", false, nil
	case end < 0:
		return "", "", false, fmt.Errorf("%s has an skl start marker with no end; fix or delete it by hand, so skl left it alone", f.name)
	}
	return text[:start], text[end:], true, nil
}

// checkHooksAreAList refuses a file where hooks is a plain key or table,
// because a [[hooks]] entry added after it would break the file.
func (f TOMLHookFile) checkHooksAreAList(text string) error {
	topLevel := true
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			topLevel = false
			if hooksTable.MatchString(trimmed) && !strings.HasPrefix(trimmed, "[[") {
				return fmt.Errorf("%s has a [hooks] table rather than a [[hooks]] list, so skl left it alone", f.name)
			}
			continue
		}
		if topLevel && topLevelHooksKey.MatchString(trimmed) {
			return fmt.Errorf("%s sets hooks with \"hooks =\" rather than [[hooks]] entries, so skl left it alone", f.name)
		}
	}
	return nil
}

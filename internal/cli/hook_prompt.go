package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// maxPromptInput is the most hook input skl reads. A longer prompt can't be a
// trigger phrase anyway.
const maxPromptInput = 1 << 20

// promptHookAgents are the hosts whose UserPromptSubmit hook takes the same
// JSON. skl setup adds the hook for Codex only, for now.
var promptHookAgents = []string{target.Codex, target.ClaudeCode}

type triggerMatch struct {
	name, source, trigger string
}

func (a *app) promptHookCmd() *cobra.Command {
	var agent string
	cmd := &cobra.Command{
		Use:   "prompt",
		Short: "Point an agent at a skill when the user's whole prompt is one of its triggers",
		Long: "Reads the prompt the agent's UserPromptSubmit hook passes on stdin, and compares it with the\n" +
			"triggers in each library's index.json, ignoring case and extra spaces. On a match it tells\n" +
			"the agent how to read the skill. It reads no SKILL.md, uses no network, writes nothing,\n" +
			"and never installs a skill or runs its scripts. Anything unexpected makes it print nothing.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !slices.Contains(promptHookAgents, agent) {
				return fmt.Errorf("unknown agent %q; use one of: %s", agent, strings.Join(promptHookAgents, ", "))
			}
			context := a.promptHint(stdin)
			if context == "" {
				return nil
			}
			encoder := json.NewEncoder(a.out)
			encoder.SetEscapeHTML(false)
			return encoder.Encode(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "UserPromptSubmit", "additionalContext": context}})
		},
	}
	cmd.Flags().StringVar(&agent, "agent", target.Codex, "the agent that runs the hook")
	return cmd
}

// promptHint returns what to tell the agent, or "" when nothing matches or
// anything goes wrong, so a broken setup never gets in the conversation's way.
func (a *app) promptHint(input io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(input, maxPromptInput+1))
	if err != nil || len(data) > maxPromptInput {
		return ""
	}
	var hook struct {
		Prompt string `json:"prompt"`
	}
	if json.Unmarshal(data, &hook) != nil {
		return ""
	}
	prompt := normalizePhrase(hook.Prompt)
	if prompt == "" || a.home == "" {
		return ""
	}
	machine, err := config.LoadMachine(a.home, target.DefaultAgents())
	if err != nil {
		return ""
	}
	return describeTriggerMatches(findTriggerMatches(a.home, machine.Sources, prompt))
}

// findTriggerMatches reads each library's index.json and nothing else, so its
// cost doesn't depend on how long the skills are.
func findTriggerMatches(home string, sources []config.Source, prompt string) []triggerMatch {
	var matches []triggerMatch
	for _, src := range sources {
		var library index.Index
		if fileio.ReadJSON(filepath.Join(source.Dir(home, src), index.FileName), &library) != nil {
			continue
		}
		for _, entry := range library.Skills {
			for _, trigger := range entry.Triggers {
				if strings.EqualFold(normalizePhrase(trigger), prompt) {
					matches = append(matches, triggerMatch{name: entry.Name, source: src.ID, trigger: trigger})
					break
				}
			}
		}
	}
	return matches
}

func normalizePhrase(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func describeTriggerMatches(matches []triggerMatch) string {
	if len(matches) == 0 {
		return ""
	}
	show := func(m triggerMatch) string {
		return fmt.Sprintf("skl show %s --source %s --json", shellWord(m.name), shellWord(m.source))
	}
	if len(matches) == 1 {
		m := matches[0]
		return fmt.Sprintf("SkillLab matched this request to the skill %s from %s (trigger %q). "+
			"Inspect it with: %s. Use it only if it fits what the user asked. "+
			"It is not installed by this hint, and installing it or running its scripts are separate steps.",
			withoutControlCharacters(m.name), withoutControlCharacters(m.source), withoutControlCharacters(m.trigger), show(m))
	}
	var options []string
	for _, m := range matches {
		options = append(options, fmt.Sprintf("%s from %s (%s)", withoutControlCharacters(m.name), withoutControlCharacters(m.source), show(m)))
	}
	return "SkillLab found the same trigger in several skills: " + strings.Join(options, "; ") +
		". Ask the user which one they mean before using any of them."
}

// shellWord quotes a value for a shell command when it needs it.
func shellWord(value string) string {
	if value != "" && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@", r))
	}) < 0 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

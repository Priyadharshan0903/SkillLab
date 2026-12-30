package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const sessionInstructions = "skl is installed. The user keeps their agent skills in their own git repo and skl installs them per project. " +
	"When a task needs a skill that no loaded skill covers, run 'skl search <words> --json', then 'skl add <name> --json' inside the project, and tell the user what you added. " +
	"skl search matches words, not meaning, so if it finds nothing or only weak matches, try two or three other wordings first. " +
	"Read any script a skill lists before running it. " +
	"Do not run 'skl push', 'skl init' or any --force flag unless the user asks."

func sessionHookOutput(agent, context string) any {
	if agent == target.Cursor {
		return map[string]string{"additional_context": context}
	}
	return map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "SessionStart", "additionalContext": context}}
}

func (a *app) hookCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:              "hook",
		Short:            "Commands that agents run from their hooks",
		Long:             "Commands that an agent runs from its hooks, added by skl setup. You don't need to run them yourself.",
		PersistentPreRun: func(*cobra.Command, []string) { a.home, _ = os.UserHomeDir() },
	}
	var agent string
	session := &cobra.Command{
		Use:   "session",
		Short: "Tell an agent session about skl",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !slices.Contains(target.Agents(), agent) {
				return fmt.Errorf("unknown agent %q; use one of: %s", agent, strings.Join(target.Agents(), ", "))
			}
			if a.home == "" {
				return nil
			}
			notes := a.sessionNotes()
			a.refreshInBackground()
			counted := &countingWriter{w: a.out}
			encoder := json.NewEncoder(counted)
			encoder.SetEscapeHTML(false)
			err := encoder.Encode(sessionHookOutput(agent, sessionContext(target.SkillsPath(a.home, true, agent))+notes))
			a.recordSessionGain(agent, counted.n)
			return err
		},
	}
	session.Flags().StringVar(&agent, "agent", target.ClaudeCode, "the agent that runs the hook")
	cmd.AddCommand(session, a.promptHookCmd(), a.hookRefreshCmd())
	return cmd
}

func sessionContext(skillsDir string) string {
	if fileio.Exists(filepath.Join(skillsDir, librarySkill, skill.FileName)) {
		return sessionInstructions
	}
	return sessionInstructions + " NOTE: the " + librarySkill + " skill is not installed in " + skillsDir +
		", so this agent cannot see skl's own instructions. Suggest the user run 'skl setup', then start a new session."
}

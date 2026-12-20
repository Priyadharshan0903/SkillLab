package cli

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const sessionInstructions = "skl is installed. The user keeps their agent skills in their own git repo and skl installs them per project. " +
	"When a task needs a skill that no loaded skill covers, run 'skl search <words> --json', then 'skl add <name> --json' inside the project, and tell the user what you added. " +
	"Read any script a skill lists before running it. " +
	"Do not run 'skl push', 'skl init' or any --force flag unless the user asks."

type sessionHookOutput struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

func (a *app) hookCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:              "hook",
		Short:            "Commands that agents run from their hooks",
		Long:             "Commands that an agent runs from its hooks, added by skl setup --hook. You don't need to run them yourself.",
		PersistentPreRun: func(*cobra.Command, []string) { a.home, _ = os.UserHomeDir() },
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "session",
		Short: "Tell a Claude Code session about skl",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			if a.home == "" {
				return
			}
			var output sessionHookOutput
			output.HookSpecificOutput.HookEventName = "SessionStart"
			output.HookSpecificOutput.AdditionalContext = sessionContext(target.ClaudeDir(a.home))
			encoder := json.NewEncoder(a.out)
			encoder.SetEscapeHTML(false)
			encoder.Encode(output)
		},
	})
	return cmd
}

func sessionContext(claudeDir string) string {
	skillsDir := filepath.Join(claudeDir, "skills")
	if fileio.Exists(filepath.Join(skillsDir, librarySkill, skill.FileName)) {
		return sessionInstructions
	}
	return sessionInstructions + " NOTE: the " + librarySkill + " skill is not installed in " + skillsDir +
		", so this agent cannot see skl's own instructions. Suggest the user run 'skl setup', then start a new session."
}

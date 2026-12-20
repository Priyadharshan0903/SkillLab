package cli

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// hookCmd holds the commands that agents run from their own hooks. Because the
// hook runs the skl binary, upgrading skl is enough to refresh what it says.
func (a *app) hookCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Commands that agents run from their hooks",
		Long:  "Commands that an agent runs from its hooks, added by skl setup --hook. You don't need to run them yourself.",
		// A hook must never fail a session, so it skips loading the machine config.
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
			var out struct {
				Hook struct {
					Event   string `json:"hookEventName"`
					Context string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			out.Hook.Event, out.Hook.Context = "SessionStart", sessionNote(target.ClaudeDir(a.home))
			enc := json.NewEncoder(a.out)
			enc.SetEscapeHTML(false)
			enc.Encode(out)
		},
	})
	return cmd
}

// sessionNote is what the agent reads at the start of a session. It adds a
// warning when the skilllab skill isn't in the folder this Claude Code reads.
func sessionNote(claudeDir string) string {
	note := "skl is installed. The user keeps their agent skills in their own git repo and skl installs them per project. " +
		"When a task needs a skill that no loaded skill covers, run 'skl search <words> --json', then 'skl add <name> --json' inside the project, and tell the user what you added. " +
		"Read any script a skill lists before running it. " +
		"Do not run 'skl push', 'skl init' or any --force flag unless the user asks."
	if !exists(filepath.Join(claudeDir, "skills", metaSkill, "SKILL.md")) {
		note += " NOTE: the " + metaSkill + " skill is not installed in " + filepath.Join(claudeDir, "skills") +
			", so this agent cannot see skl's own instructions. Suggest the user run 'skl setup', then start a new session."
	}
	return note
}

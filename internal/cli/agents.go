package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

type agentStatus struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
}

func (a *app) agentsCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "agents [name]...",
		Short: "Show or choose the agents that get this project's skills",
		Long: "Without names, shows which agents get this project's skills.\n" +
			"With names, uses exactly those agents and updates the installed skills to match.",
		RunE: func(_ *cobra.Command, names []string) error {
			s, err := a.scopeFor(global)
			if err != nil {
				return err
			}
			if !s.exists {
				return fmt.Errorf("no %s here; add a skill with skl add <name>, or use --global", config.ProjectFile)
			}
			if len(names) == 0 {
				a.printAgents(s)
				return nil
			}
			slices.Sort(names)
			s.agents = slices.Compact(names)
			if err := a.installAndReport(s, nil, force); err != nil {
				return err
			}
			if !a.json {
				a.printf("Agents: %s\n", strings.Join(s.agents, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "use your global skills, and the default for new projects")
	cmd.Flags().BoolVar(&force, "force", false, "replace or remove installed copies even if they were edited")
	return cmd
}

func (a *app) printAgents(s *scope) {
	var agents []agentStatus
	for _, name := range target.Agents() {
		agents = append(agents, agentStatus{
			Name:    name,
			Enabled: slices.Contains(s.agents, name),
			Path:    target.SkillsPath(s.root, s.global, name),
		})
	}
	a.print(map[string]any{"agents": agents}, func() {
		for _, agent := range agents {
			state := "off"
			if agent.Enabled {
				state = "on"
			}
			a.printf("%-12s %-4s %s\n", agent.Name, state, a.shortPath(agent.Path))
		}
	})
}

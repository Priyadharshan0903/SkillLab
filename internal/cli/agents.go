package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

func (a *app) agentsCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "agents [name]...",
		Short: "Show or choose the agents that get this project's skills",
		Long: "Without names, shows which agents get this project's skills.\n" +
			"With names, uses exactly those agents and updates the installed skills to match.",
		RunE: func(_ *cobra.Command, names []string) error {
			s, err := a.scope(global)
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
			if err := a.change(s, nil, force); err != nil {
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
	type agent struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
		Path    string `json:"path"`
	}
	var list []agent
	for _, name := range target.Agents() {
		list = append(list, agent{name, slices.Contains(s.agents, name), target.Path(s.root, s.global, name)})
	}
	a.print(map[string]any{"agents": list}, func() {
		for _, g := range list {
			state := "off"
			if g.Enabled {
				state = "on"
			}
			a.printf("%-12s %-4s %s\n", g.Name, state, a.short(g.Path))
		}
	})
}

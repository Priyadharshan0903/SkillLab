package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

func (a *app) showCmd() *cobra.Command {
	var sourceAddress string
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Read a local library skill without installing it",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := args[0]
			if err := a.requireSources(); err != nil {
				return err
			}
			found, err := a.findSkillToAdd(name, a.globalScope(), sourceAddress)
			if err != nil {
				return err
			}
			scripts, err := skill.Scripts(found.Dir)
			if err != nil {
				return err
			}
			loaded, err := skill.Load(found.Dir)
			if err != nil {
				return err
			}
			a.print(map[string]any{
				"name":     name,
				"source":   found.Source,
				"path":     filepath.Join(found.Dir, skill.FileName),
				"keywords": append([]string{}, loaded.Keywords...),
				"content":  loaded.Text,
				"scripts":  append([]string{}, scripts...),
			}, func() {
				a.printf("%s", withoutControlCharacters(loaded.Text, '\n', '\t'))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to read from")
	return cmd
}

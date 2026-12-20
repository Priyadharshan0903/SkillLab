package cli

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/skill"
)

// showCmd reads a skill from a configured local source without installing it.
func (a *app) showCmd() *cobra.Command {
	var ref string
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Read a local library skill without installing it",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := a.needSources(); err != nil {
				return err
			}
			scope, err := a.scope(true)
			if err != nil {
				return err
			}
			w, err := a.locate(args[0], scope, ref)
			if err != nil {
				return err
			}
			scripts, err := skill.Scripts(w.Dir)
			if err != nil {
				return err
			}
			path := filepath.Join(w.Dir, skill.FileName)
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			a.print(map[string]any{"name": args[0], "source": w.Source, "path": path, "content": string(data), "scripts": append([]string{}, scripts...)}, func() {
				a.printf("%s", strings.Map(func(r rune) rune {
					if r != '\n' && r != '\t' && unicode.IsControl(r) {
						return -1
					}
					return r
				}, string(data)))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to read from")
	return cmd
}

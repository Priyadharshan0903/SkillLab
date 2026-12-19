package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// Commands about the skills repo itself: init, list, search, new and index.

func (a *app) initCmd() *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "init --repo <url>",
		Short: "Set up a skills repo on this machine",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			src, err := source.Parse(repo)
			if err != nil {
				return err
			}
			added := true
			if known, err := a.findSource(repo); err == nil {
				src, added = known, false
			}
			dir := a.sourceDir(src)
			if err := a.git().Clone(src, dir); err != nil {
				return err
			}
			if added {
				a.machine.Sources = append(a.machine.Sources, src)
				if err := a.machine.Save(a.home); err != nil {
					return err
				}
			}
			a.print(map[string]any{"source": src.ID, "path": dir, "added": added}, func() {
				if added {
					a.printf("Set up %s in %s\n", src.ID, a.short(dir))
				} else {
					a.printf("%s is already set up in %s\n", src.ID, a.short(dir))
				}
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "skills repo, such as github.com/you/my-skills")
	cmd.MarkFlagRequired("repo")
	return cmd
}

type listed struct {
	index.Entry
	Source string `json:"source"`
}

// entries reads the index of every source.
func (a *app) entries() ([]listed, error) {
	if err := a.needSources(); err != nil {
		return nil, err
	}
	out := []listed{}
	for _, s := range a.machine.Sources {
		idx, err := index.Load(a.sourceDir(s), target.Agents())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.ID, err)
		}
		for _, e := range idx.Skills {
			out = append(out, listed{e, s.ID})
		}
	}
	return out, nil
}

func (a *app) printEntries(list []listed, none string) {
	a.print(map[string]any{"skills": list}, func() {
		if len(list) == 0 {
			a.printf("%s\n", none)
		}
		for _, e := range list {
			a.printf("%s\n    %s\n", plain(e.Name), plain(e.Description))
			if len(a.machine.Sources) > 1 {
				a.printf("    from %s\n", e.Source)
			}
		}
	})
}

func (a *app) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List every skill you can add",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			list, err := a.entries()
			if err != nil {
				return err
			}
			a.printEntries(list, "No skills yet. Create one with: skl new <name>")
			return nil
		},
	}
}

func (a *app) searchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "search <words>...",
		Short: "Find skills by name, description or tag",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, words []string) error {
			if strings.TrimSpace(strings.Join(words, "")) == "" {
				return errors.New("give at least one word to search for")
			}
			list, err := a.entries()
			if err != nil {
				return err
			}
			a.printEntries(index.Search(list, func(l listed) index.Entry { return l.Entry }, words), "No skills match.")
			return nil
		},
	}
}

// skillsRepo picks the repo that new and index work on: the given one, else the
// current folder if it is a skills repo, else the only source.
func (a *app) skillsRepo(ref string) (string, error) {
	if ref != "" {
		src, err := a.findSource(ref)
		return a.sourceDir(src), err
	}
	if isFile(filepath.Join(a.cwd, index.FileName)) && isDir(filepath.Join(a.cwd, "skills")) {
		return a.cwd, nil
	}
	if err := a.needSources(); err != nil {
		return "", err
	}
	if len(a.machine.Sources) > 1 {
		return "", errors.New("you have several skills repos; choose one with --source")
	}
	return a.sourceDir(a.machine.Sources[0]), nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

const skillTemplate = `---
name: %s
# Say what the skill does and when an agent should use it.
description: ""
tags: []
---

# %s

`

func (a *app) newCmd() *cobra.Command {
	var ref string
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Start a new skill in your skills repo",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := args[0]
			if err := skill.ValidateName(name); err != nil {
				return err
			}
			repo, err := a.skillsRepo(ref)
			if err != nil {
				return err
			}
			dir := filepath.Join(repo, "skills", name)
			if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
				return err
			}
			if err := os.Mkdir(dir, 0o755); errors.Is(err, os.ErrExist) {
				return fmt.Errorf("%s already exists", a.short(dir))
			} else if err != nil {
				return err
			}
			path := filepath.Join(dir, skill.FileName)
			title := strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "-", " ")
			if err := os.WriteFile(path, fmt.Appendf(nil, skillTemplate, name, title), 0o644); err != nil {
				return err
			}
			a.print(map[string]string{"name": name, "path": path, "repo": repo}, func() {
				a.printf("Created %s\nFill in the description, run skl index, then commit and push %s\n", a.short(path), a.short(repo))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	return cmd
}

func (a *app) indexCmd() *cobra.Command {
	var ref string
	cmd := &cobra.Command{
		Use:   "index [path]",
		Short: "Rebuild index.json in your skills repo",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			var repo string
			var err error
			if len(args) == 1 {
				repo, err = filepath.Abs(args[0])
			} else {
				repo, err = a.skillsRepo(ref)
			}
			if err != nil {
				return err
			}
			idx, err := index.Build(repo, target.Agents())
			if err != nil {
				return err
			}
			changed, err := index.Save(repo, idx)
			if err != nil {
				return err
			}
			path := filepath.Join(repo, index.FileName)
			a.print(map[string]any{"path": path, "skills": len(idx.Skills), "changed": changed}, func() {
				state := "already up to date"
				if changed {
					state = "updated"
				}
				a.printf("%s %s (skills: %d)\n", a.short(path), state, len(idx.Skills))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	return cmd
}

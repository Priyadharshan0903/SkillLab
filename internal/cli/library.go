package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// Commands about the skills repo itself: init, list, search, new, import, index
// and push.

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
				if !slices.Contains(a.machine.Skills, metaSkill) {
					a.printf("Next, teach your agents to find skills in it: skl setup\n")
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
		Short: "Search names, tags, descriptions and SKILL.md text",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, words []string) error {
			if strings.TrimSpace(strings.Join(words, "")) == "" {
				return errors.New("give at least one word to search for")
			}
			list, err := a.entries()
			if err != nil {
				return err
			}
			// Verify the indexed triggers against the current file before offering
			// a match to an agent. A removed skill must never be advertised.
			live := list[:0]
			for _, item := range list {
				if err := skill.ValidateName(item.Name); err != nil {
					return err
				}
				src, err := a.findSource(item.Source)
				if err != nil {
					return err
				}
				dir, ok := source.SkillDir(a.sourceDir(src), item.Name)
				if !ok {
					continue
				}
				path := filepath.Join(dir, skill.FileName)
				info, err := os.Lstat(path)
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					continue
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				meta, err := skill.ParseFile(dir, data)
				if err != nil {
					return err
				}
				if meta.Name != item.Name {
					return fmt.Errorf("%s: name does not match %s", path, item.Name)
				}
				item.Description = meta.Description
				item.Triggers = meta.Triggers
				item.Tags = append([]string{}, meta.Tags...)
				item.Agents = meta.Agents
				if len(item.Agents) == 0 {
					item.Agents = target.Agents()
				}
				item.Text = string(data)
				live = append(live, item)
			}
			a.printEntries(index.Search(live, func(l listed) index.Entry { return l.Entry }, words), "No skills match.")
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
# Optional phrases for skl catalog
# metadata:
#   triggers: ["my custom request"]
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
				a.printf("Created %s\nFill in the description and instructions, then run: skl push\n", a.short(path))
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

type imported struct {
	Name   string   `json:"name"`
	Action string   `json:"action"` // added, replaced or unchanged
	Path   string   `json:"path"`
	Files  []string `json:"files"`

	from string
}

func (a *app) importCmd() *cobra.Command {
	var ref string
	var force, allowSecrets bool
	cmd := &cobra.Command{
		Use:   "import <folder>...",
		Short: "Copy skill folders you already have into your skills repo",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, folders []string) error {
			repo, err := a.skillsRepo(ref)
			if err != nil {
				return err
			}
			// Check every folder before copying any.
			var list []imported
			for _, folder := range folders {
				im, err := planImport(folder, repo, force)
				if err != nil {
					return err
				}
				if !allowSecrets {
					if err := checkSecrets(im.from); err != nil {
						return fmt.Errorf("nothing was imported: %w", err)
					}
				}
				if slices.ContainsFunc(list, func(other imported) bool { return other.Name == im.Name }) {
					return fmt.Errorf("two of these folders have a skill named %q", im.Name)
				}
				list = append(list, *im)
			}
			skills := filepath.Join(repo, "skills")
			if err := os.MkdirAll(skills, 0o755); err != nil {
				return err
			}
			for _, im := range list {
				if im.Action == "unchanged" {
					continue
				}
				if err := skill.Place(im.from, im.Path, skills, nil); err != nil {
					return fmt.Errorf("%s: %w", im.Name, err)
				}
			}
			a.print(map[string]any{"repo": repo, "skills": list}, func() {
				for _, im := range list {
					a.printf("%-9s  %s\n", im.Action, a.short(im.Path))
					for _, f := range im.Files {
						a.printf("           %s\n", plain(f))
					}
				}
				a.printf("Check the files above, then publish with: skl push\n")
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	cmd.Flags().BoolVar(&force, "force", false, "replace a skill that is already in the skills repo")
	cmd.Flags().BoolVar(&allowSecrets, "allow-secrets", false, "import files even if they look like credentials")
	return cmd
}

// checkSecrets returns an error naming the files in dir that look like credentials.
func checkSecrets(dir string) error {
	found, err := skill.Secrets(dir)
	if err != nil || len(found) == 0 {
		return err
	}
	var b strings.Builder
	for _, s := range found {
		fmt.Fprintf(&b, "\n  %s: %s", plain(s.File), s.Reason)
	}
	return fmt.Errorf("these files look like they hold secrets:%s\nRemove them, or use --allow-secrets if they are safe to share", b.String())
}

func planImport(folder, repo string, force bool) (*imported, error) {
	from, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	if from, err = filepath.EvalSymlinks(from); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s doesn't exist", folder)
	} else if err != nil {
		return nil, err
	}
	s, err := skill.Read(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s is not a skill folder: it has no %s", folder, skill.FileName)
	} else if err != nil {
		return nil, err
	}
	im := &imported{Name: s.Name, Action: "added", Path: filepath.Join(repo, "skills", s.Name), from: from}
	if im.Files, err = skill.Files(from); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(im.Path); errors.Is(err, os.ErrNotExist) {
		return im, nil
	} else if err != nil {
		return nil, err
	}
	hash, err := skill.Hash(from)
	if err != nil {
		return nil, err
	}
	old, oldErr := skill.Hash(im.Path)
	switch {
	case oldErr == nil && old == hash:
		im.Action = "unchanged"
	case force:
		im.Action = "replaced"
	default:
		return nil, fmt.Errorf("your skills repo already has a different %s; use --force to replace it", s.Name)
	}
	return im, nil
}

func (a *app) pushCmd() *cobra.Command {
	var ref, message string
	var allowSecrets bool
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Rebuild index.json, then commit and push your skills",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			repo, err := a.skillsRepo(ref)
			if err != nil {
				return err
			}
			// Stop before touching git if any skill is broken.
			if _, err := index.Build(repo, target.Agents()); err != nil {
				return fmt.Errorf("nothing was pushed: %w", err)
			}
			if skills := filepath.Join(repo, "skills"); !allowSecrets && isDir(skills) {
				if err := checkSecrets(skills); err != nil {
					return fmt.Errorf("nothing was pushed: %w", err)
				}
			}
			git := a.git()
			// Pull first, so the new index also covers skills from other machines.
			if err := git.DropIndex(repo); err != nil {
				return err
			}
			pullErr := git.Pull(repo)
			idx, err := index.Build(repo, target.Agents())
			if err == nil {
				_, err = index.Save(repo, idx)
			}
			if pullErr != nil {
				return fmt.Errorf("nothing was pushed; if this repo and the remote have both changed, combine them with git pull in %s: %w", a.short(repo), pullErr)
			} else if err != nil {
				return fmt.Errorf("nothing was pushed: %w", err)
			}
			skills, _, err := git.Commit(repo, message)
			if err != nil {
				return err
			}
			pushed, err := git.Push(repo)
			if err != nil {
				return fmt.Errorf("your changes are committed on this machine but not pushed; run skl push again: %w", err)
			}
			a.print(map[string]any{"repo": repo, "skills": append([]string{}, skills...), "pushed": pushed}, func() {
				switch {
				case !pushed:
					a.printf("Nothing to push.\n")
				case len(skills) == 0:
					a.printf("Pushed.\n")
				default:
					a.printf("Pushed: %s\nRun skl update to refresh installed copies.\n", plain(strings.Join(skills, ", ")))
				}
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	cmd.Flags().StringVarP(&message, "message", "m", "", "commit message")
	cmd.Flags().BoolVar(&allowSecrets, "allow-secrets", false, "push files even if they look like credentials")
	return cmd
}

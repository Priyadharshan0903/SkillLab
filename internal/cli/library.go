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

const newSkillTemplate = `---
name: %s
# Say what the skill does and when an agent should use it.
description: ""
tags: []
# Optional: other words people use for this skill, for skl search,
# and phrases for skl catalog
# metadata:
#   keywords: []
#   triggers: ["my custom request"]
---

# %s

`

var errSkillFolderExists = errors.New("the skill folder already exists")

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
			configured, err := a.findSource(repo)
			isNew := err != nil
			if !isNew {
				src = configured
			}
			dir := a.sourceDir(src)
			if err := a.git().Clone(src, dir); err != nil {
				return err
			}
			if isNew {
				a.machine.Sources = append(a.machine.Sources, src)
				if err := a.machine.Save(a.home); err != nil {
					return err
				}
			}
			a.print(map[string]any{"source": src.ID, "path": dir, "added": isNew}, func() {
				if isNew {
					a.printf("Set up %s in %s\n", src.ID, a.shortPath(dir))
				} else {
					a.printf("%s is already set up in %s\n", src.ID, a.shortPath(dir))
				}
				if !slices.Contains(a.machine.Skills, librarySkill) {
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

func (a *app) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List every skill you can add",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			entries, err := a.indexedSkills()
			if err != nil {
				return err
			}
			a.printEntries(entries, "No skills yet. Create one with: skl new <name>")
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
			query := strings.Join(words, " ")
			if strings.TrimSpace(query) == "" {
				return errors.New("give at least one word to search for")
			}
			entries, err := a.indexedSkills()
			if err != nil {
				return err
			}
			var current []index.Entry
			for _, entry := range entries {
				refreshed, exists, err := a.refreshEntry(entry)
				if err != nil {
					return err
				}
				if exists {
					current = append(current, refreshed)
				}
			}
			results := index.Search(current, query)
			a.gainNoResults = len(results) == 0
			a.printSearchResults(results, query)
			return nil
		},
	}
}

type listedSkill struct {
	index.Entry
	Source string `json:"source"`
}

func (a *app) indexedSkills() ([]index.Entry, error) {
	if err := a.requireSources(); err != nil {
		return nil, err
	}
	entries := []index.Entry{}
	for _, src := range a.machine.Sources {
		loaded, err := index.Load(a.sourceDir(src), target.Agents())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src.ID, err)
		}
		for _, entry := range loaded.Skills {
			entry.Source = src.ID
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

func (a *app) refreshEntry(entry index.Entry) (refreshed index.Entry, exists bool, err error) {
	if err := skill.ValidateName(entry.Name); err != nil {
		return entry, false, err
	}
	src, err := a.findSource(entry.Source)
	if err != nil {
		return entry, false, err
	}
	dir, exists := source.SkillDir(a.sourceDir(src), entry.Name)
	path := filepath.Join(dir, skill.FileName)
	if !exists || !isFileNotLink(path) {
		return entry, false, nil
	}
	loaded, err := skill.LoadFromAnyFolder(dir)
	if err != nil {
		return entry, false, err
	}
	if loaded.Name != entry.Name {
		return entry, false, fmt.Errorf("%s: name does not match %s", path, entry.Name)
	}
	entry.Describe(loaded, target.Agents())
	entry.Text = loaded.Text
	return entry, true, nil
}

func (a *app) printEntries(entries []index.Entry, messageWhenEmpty string) {
	listed := make([]listedSkill, len(entries))
	for i, entry := range entries {
		listed[i] = listedSkill{entry, entry.Source}
	}
	a.print(map[string]any{"skills": listed}, func() {
		if len(entries) == 0 {
			a.printf("%s\n", messageWhenEmpty)
		}
		for _, entry := range entries {
			a.printf("%s\n    %s\n", withoutControlCharacters(entry.Name), withoutControlCharacters(entry.Description))
			if len(a.machine.Sources) > 1 {
				a.printf("    from %s\n", entry.Source)
			}
		}
	})
}

// searchHit is what search --json prints for a skill: only what an agent needs
// to choose one. agents is left out when the skill works with every agent.
type searchHit struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Triggers    []string `json:"triggers,omitempty"`
	Agents      []string `json:"agents,omitempty"`
	Source      string   `json:"source"`
	Match       string   `json:"match"`
}

func (a *app) printSearchResults(results []index.Result, query string) {
	hits := make([]searchHit, len(results))
	for i, result := range results {
		hits[i] = searchHit{Name: result.Name, Description: result.Description, Triggers: result.Triggers, Source: result.Source, Match: result.Match}
		if !slices.Equal(slices.Sorted(slices.Values(result.Agents)), target.Agents()) {
			hits[i].Agents = result.Agents
		}
	}
	a.print(map[string]any{"skills": hits}, func() {
		if len(results) == 0 {
			a.printf("No skill fits %q. Try other words, or carry on without a skill.\n", withoutControlCharacters(query))
			return
		}
		if results[0].Match == index.WeakMatch {
			a.printf("These skills only mention your words in their SKILL.md text, so check that one fits before you add it:\n")
		}
		for _, result := range results {
			a.printf("%s  [%s]\n    %s\n", withoutControlCharacters(result.Name), result.Match, withoutControlCharacters(result.Description))
			if len(a.machine.Sources) > 1 {
				a.printf("    from %s\n", result.Source)
			}
		}
	})
}

func (a *app) newCmd() *cobra.Command {
	var sourceAddress string
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Start a new skill in your skills repo",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := args[0]
			if err := skill.ValidateName(name); err != nil {
				return err
			}
			repo, err := a.skillsRepo(sourceAddress)
			if err != nil {
				return err
			}
			title := strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "-", " ")
			path, err := createSkill(repo, name, fmt.Appendf(nil, newSkillTemplate, name, title))
			if errors.Is(err, errSkillFolderExists) {
				return fmt.Errorf("%s already exists", a.shortPath(filepath.Dir(path)))
			}
			if err != nil {
				return err
			}
			a.print(map[string]string{"name": name, "path": path, "repo": repo}, func() {
				a.printf("Created %s\nFill in the description and instructions, then run: skl push\n", a.shortPath(path))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	return cmd
}

func createSkill(repo, name string, content []byte) (path string, err error) {
	dir := filepath.Join(repo, "skills", name)
	path = filepath.Join(dir, skill.FileName)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return path, err
	}
	if err := os.Mkdir(dir, 0o755); errors.Is(err, os.ErrExist) {
		return path, errSkillFolderExists
	} else if err != nil {
		return path, err
	}
	return path, os.WriteFile(path, content, 0o644)
}

func (a *app) indexCmd() *cobra.Command {
	var sourceAddress string
	cmd := &cobra.Command{
		Use:   "index [path]",
		Short: "Rebuild index.json in your skills repo",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			repo, err := a.repoToIndex(args, sourceAddress)
			if err != nil {
				return err
			}
			built, err := index.Build(repo, target.Agents())
			if err != nil {
				return err
			}
			changed, err := index.Save(repo, built)
			if err != nil {
				return err
			}
			path := filepath.Join(repo, index.FileName)
			a.print(map[string]any{"path": path, "skills": len(built.Skills), "changed": changed}, func() {
				state := "already up to date"
				if changed {
					state = "updated"
				}
				a.printf("%s %s (skills: %d)\n", a.shortPath(path), state, len(built.Skills))
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	return cmd
}

func (a *app) repoToIndex(args []string, sourceAddress string) (string, error) {
	if len(args) == 1 {
		return filepath.Abs(args[0])
	}
	return a.skillsRepo(sourceAddress)
}

func (a *app) skillsRepo(sourceAddress string) (string, error) {
	insideSkillsRepo := isFile(filepath.Join(a.cwd, index.FileName)) && isFolder(filepath.Join(a.cwd, "skills"))
	if sourceAddress == "" && insideSkillsRepo {
		return a.cwd, nil
	}
	src, err := a.chosenOrOnlySource(sourceAddress)
	if err != nil {
		return "", err
	}
	return a.sourceDir(src), nil
}

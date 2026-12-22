package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

func (a *app) addCmd() *cobra.Command {
	var global, force bool
	var sourceAddress string
	cmd := &cobra.Command{
		Use:   "add <name>...",
		Short: "Add skills to this project and install them",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, names []string) error {
			if err := a.requireSources(); err != nil {
				return err
			}
			s, err := a.scopeFor(global)
			if err != nil {
				return err
			}
			if err := a.addSkillsToScope(s, names, sourceAddress); err != nil {
				return err
			}
			return a.installAndReport(s, names, force)
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "install for every project on this machine")
	cmd.Flags().BoolVar(&force, "force", false, "replace an installed copy even if it was edited")
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to take the skill from")
	return cmd
}

func (a *app) addSkillsToScope(s *scope, names []string, sourceAddress string) error {
	if len(s.agents) == 0 {
		return fmt.Errorf("%s lists no agents; add some of: %s", s.listName(), strings.Join(target.Agents(), ", "))
	}
	sourceCount := len(s.sources)
	for _, name := range names {
		found, err := a.findSkillToAdd(name, s, sourceAddress)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(s.agents, found.Supports) {
			return fmt.Errorf("%s only supports %s, which %s doesn't list under \"agents\"", name, strings.Join(found.Agents, ", "), s.listName())
		}
		if !slices.ContainsFunc(s.sources, func(id string) bool { return source.SameID(id, found.Source) }) {
			s.sources = append(s.sources, found.Source)
		}
		s.addSkill(name)
	}
	if len(s.sources) == sourceCount {
		return nil
	}
	return a.rejectAmbiguousSkills(s)
}

func (a *app) rejectAmbiguousSkills(s *scope) error {
	for _, name := range s.skills {
		if _, err := a.findSkill(name, s.sources); err != nil && !errors.Is(err, errSkillNotFound) {
			return err
		}
	}
	return nil
}

func (a *app) removeCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "remove <name>...",
		Short: "Remove skills from this project and uninstall them",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, names []string) error {
			s, err := a.scopeFor(global)
			if err != nil {
				return err
			}
			for _, name := range names {
				if !s.removeSkill(name) {
					return fmt.Errorf("%s is not listed in %s", name, s.listName())
				}
			}
			return a.installAndReport(s, names, force)
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "remove from your global skills")
	cmd.Flags().BoolVar(&force, "force", false, "remove an installed copy even if it was edited")
	return cmd
}

func (a *app) syncCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Make the installed skills match " + config.ProjectFile,
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			s, err := a.scopeFor(global)
			if err != nil {
				return err
			}
			if !s.exists {
				return fmt.Errorf("no %s here; add a skill with: skl add <name>", config.ProjectFile)
			}
			actions, err := a.plan(s, nil, force)
			if err != nil {
				return err
			}
			if err := target.Apply(actions); err != nil {
				return err
			}
			if s.global {
				a.refreshLaunchers()
			}
			return a.report(newResult(s, actions))
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "sync your global skills instead of this project")
	cmd.Flags().BoolVar(&force, "force", false, "replace or remove installed copies even if they were edited")
	return cmd
}

func (a *app) updateCmd() *cobra.Command {
	var force, all bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Pull every skills repo, then sync your global skills and this project",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.requireSources(); err != nil {
				return err
			}
			if err := a.pullSources(); err != nil {
				return fmt.Errorf("no installed skills were changed: %w", err)
			}
			scopes, err := a.scopesInUse(false, all)
			if err != nil {
				return err
			}
			var results []result
			var allActions []target.Action
			for _, s := range scopes {
				actions, err := a.plan(s, nil, force)
				if err != nil {
					return fmt.Errorf("no installed skills were changed: %s: %w", s.root, err)
				}
				allActions = append(allActions, actions...)
				results = append(results, newResult(s, actions))
			}
			if err := target.Apply(allActions); err != nil {
				return err
			}
			a.refreshLaunchers()
			return a.report(results...)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace or remove installed copies even if they were edited")
	cmd.Flags().BoolVar(&all, "all", false, "include every known project on this machine")
	return cmd
}

func (a *app) pullSources() error {
	var failures []error
	for _, src := range a.machine.Sources {
		if err := a.git().Pull(a.sourceDir(src)); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", src.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (a *app) plan(s *scope, onlyNames []string, force bool) ([]target.Action, error) {
	wanted := map[string]target.WantedSkill{}
	for _, name := range s.skills {
		if onlyNames != nil && !slices.Contains(onlyNames, name) {
			continue
		}
		found, err := a.findSkill(name, s.sources)
		if err != nil {
			return nil, err
		}
		wanted[name] = found
	}
	folders, err := target.Folders(s.root, s.global, s.agents, wanted)
	if err != nil {
		return nil, err
	}
	return target.Plan(folders, onlyNames, force)
}

func (a *app) installAndReport(s *scope, onlyNames []string, force bool) error {
	installed, err := a.installAndSave(s, onlyNames, force)
	if err != nil {
		return err
	}
	return a.report(installed)
}

func (a *app) installAndSave(s *scope, onlyNames []string, force bool) (result, error) {
	actions, err := a.plan(s, onlyNames, force)
	if err != nil {
		return result{}, err
	}
	if conflicts := conflictsIn(actions); len(conflicts) > 0 {
		return newResult(s, conflicts), nil
	}
	if err := target.Apply(actions); err != nil {
		return result{}, err
	}
	if err := a.saveScope(s); err != nil {
		return newResult(s, actions), err
	}
	if s.global {
		a.refreshLaunchers()
	}
	return newResult(s, actions), nil
}

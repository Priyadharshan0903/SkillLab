package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// Commands that change agent folders: add, remove, sync and update.

// scope is where skills get installed: one project, or the whole machine.
type scope struct {
	global  bool
	root    string
	exists  bool // whether the project has a .skilllab.json
	sources []string
	agents  []string
	skills  []string
}

func (a *app) scope(global bool) (*scope, error) {
	if global {
		s := &scope{global: true, root: a.home, exists: true, agents: a.machine.Agents, skills: a.machine.Skills}
		for _, src := range a.machine.Sources {
			s.sources = append(s.sources, src.ID)
		}
		return s, nil
	}
	root, err := config.FindProject(a.cwd, a.home)
	if err != nil {
		return nil, err
	}
	return a.projectScope(root)
}

func (a *app) projectScope(root string) (*scope, error) {
	p, exists, err := config.LoadProject(root, a.machine.Agents)
	if err != nil {
		return nil, err
	}
	return &scope{root: root, exists: exists, sources: p.Sources, agents: p.Agents, skills: p.Skills}, nil
}

func (s *scope) file() string {
	if s.global {
		return "your global skills"
	}
	return config.ProjectFile
}

func (a *app) save(s *scope) error {
	if s.global {
		a.machine.Agents, a.machine.Skills = s.agents, s.skills
		return a.machine.Save(a.home)
	}
	p := &config.Project{Sources: s.sources, Agents: s.agents, Skills: s.skills}
	return p.Save(s.root)
}

var errNotFound = errors.New("skill not found")

// resolve finds the one source that has a skill.
func (a *app) resolve(name string, sourceIDs []string) (target.Wanted, error) {
	return a.resolveIn(name, sourceIDs, a.sourceDir)
}

func (a *app) resolveIn(name string, sourceIDs []string, dirFor func(config.Source) string) (target.Wanted, error) {
	var w target.Wanted
	if err := skill.ValidateName(name); err != nil {
		return w, err
	}
	for _, id := range sourceIDs {
		src, err := a.findSource(id)
		if err != nil {
			return w, err
		}
		dir, ok := source.SkillDir(dirFor(src), name)
		if !ok {
			continue
		}
		if w.Dir == dir {
			continue // the same source listed twice
		}
		if w.Dir != "" {
			return w, fmt.Errorf("both %s and %s have a skill named %q; keep only one of them in \"sources\", or rename one skill", w.Source, src.ID, name)
		}
		w = target.Wanted{Dir: dir, Source: src.ID}
	}
	if w.Dir == "" {
		return w, fmt.Errorf("%w: %q in %s; run skl update to get new skills, or skl list to see them all", errNotFound, name, strings.Join(sourceIDs, ", "))
	}
	s, err := skill.Load(w.Dir)
	if err != nil {
		return w, err
	}
	w.Agents = s.Agents
	return w, nil
}

// plan resolves the scope's skills and compares them with what is installed.
func (a *app) plan(s *scope, only []string, force bool) ([]target.Action, error) {
	wanted := map[string]target.Wanted{}
	for _, name := range s.skills {
		if only != nil && !slices.Contains(only, name) {
			continue
		}
		w, err := a.resolve(name, s.sources)
		if err != nil {
			return nil, err
		}
		wanted[name] = w
	}
	folders, err := target.Folders(s.root, s.global, s.agents, wanted)
	if err != nil {
		return nil, err
	}
	return target.Plan(folders, only, force)
}

type result struct {
	Scope   string          `json:"scope"`
	Root    string          `json:"root"`
	Actions []target.Action `json:"actions"`
	Warning string          `json:"warning,omitempty"`
}

func newResult(s *scope, actions []target.Action) result {
	r := result{Scope: "project", Root: s.root, Actions: append([]target.Action{}, actions...)}
	if s.global {
		r.Scope = "global"
	}
	return r
}

func conflicts(actions []target.Action) int {
	n := 0
	for _, act := range actions {
		if act.Kind == target.Conflict {
			n++
		}
	}
	return n
}

// report prints what happened and returns an error if anything was left alone.
func (a *app) report(results ...result) error {
	if results == nil {
		results = []result{}
	}
	left := 0
	for i, r := range results {
		left += conflicts(r.Actions)
		if r.Scope == "project" && conflicts(r.Actions) == 0 {
			if err := a.remember(r.Root); err != nil {
				results[i].Warning = fmt.Sprintf("Project synced, but could not register it for --all: %v", err)
			}
		}
	}
	out := map[string]any{"ok": left == 0, "results": results}
	if len(a.files) > 0 {
		out["files"] = a.files
	}
	a.print(out, func() {
		for _, f := range a.files {
			a.printf("%-9s  %s\n", f.Action, a.short(f.Path))
		}
		for _, r := range results {
			a.printResult(r)
			if r.Warning != "" {
				a.printf("Warning: %s\n", plain(r.Warning))
			}
		}
		if left > 0 {
			a.printf("\nLeft alone: %d. See the reasons above.\n", left)
		}
	})
	if left > 0 {
		return errReported
	}
	return nil
}

func (a *app) printResult(r result) {
	unchanged := 0
	for _, act := range r.Actions {
		if act.Kind == target.Unchanged {
			unchanged++
			continue
		}
		a.printf("%-9s  %s  (%s)\n", act.Kind, a.short(act.Path), strings.Join(act.Agents, ", "))
		if act.Reason != "" {
			a.printf("           %s\n", act.Reason)
		}
		for _, f := range act.Scripts {
			a.printf("           contains a script, not run: %s\n", plain(f))
		}
	}
	if unchanged == len(r.Actions) {
		a.printf("The %s skills are up to date.\n", r.Scope)
	}
}

func (a *app) addCmd() *cobra.Command {
	var global, force bool
	var ref string
	cmd := &cobra.Command{
		Use:   "add <name>...",
		Short: "Add skills to this project and install them",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, names []string) error {
			if err := a.needSources(); err != nil {
				return err
			}
			s, err := a.scope(global)
			if err != nil {
				return err
			}
			if len(s.agents) == 0 {
				return fmt.Errorf("%s lists no agents; add some of: %s", s.file(), strings.Join(target.Agents(), ", "))
			}
			before := len(s.sources)
			for _, name := range names {
				w, err := a.locate(name, s, ref)
				if err != nil {
					return err
				}
				if !slices.ContainsFunc(s.agents, func(agent string) bool {
					return len(w.Agents) == 0 || slices.Contains(w.Agents, agent)
				}) {
					return fmt.Errorf("%s only supports %s, which %s doesn't list under \"agents\"", name, strings.Join(w.Agents, ", "), s.file())
				}
				if !slices.ContainsFunc(s.sources, func(id string) bool { return source.SameID(id, w.Source) }) {
					s.sources = append(s.sources, w.Source)
				}
				if !slices.Contains(s.skills, name) {
					s.skills = append(s.skills, name)
				}
			}
			if len(s.sources) > before {
				// The new source could also have a skill that was already listed.
				for _, name := range s.skills {
					if _, err := a.resolve(name, s.sources); err != nil && !errors.Is(err, errNotFound) {
						return err
					}
				}
			}
			return a.change(s, names, force)
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "install for every project on this machine")
	cmd.Flags().BoolVar(&force, "force", false, "replace an installed copy even if it was edited")
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to take the skill from")
	return cmd
}

// locate finds a skill to add: in the given source, else in the sources the
// project already uses, else in any source on this machine.
func (a *app) locate(name string, s *scope, ref string) (target.Wanted, error) {
	if ref != "" {
		return a.resolve(name, []string{ref})
	}
	if len(s.sources) > 0 {
		w, err := a.resolve(name, s.sources)
		if !errors.Is(err, errNotFound) {
			return w, err
		}
	}
	var all []string
	for _, src := range a.machine.Sources {
		all = append(all, src.ID)
	}
	w, err := a.resolve(name, all)
	if err != nil && !errors.Is(err, errNotFound) && len(all) > 1 {
		err = fmt.Errorf("%w; or choose one with --source", err)
	}
	return w, err
}

// change installs or removes the named skills, or all of them if names is nil,
// and then records it. If any of them can't be changed, nothing is.
func (a *app) change(s *scope, names []string, force bool) error {
	actions, err := a.plan(s, names, force)
	if err != nil {
		return err
	}
	if conflicts(actions) > 0 {
		blocked := slices.DeleteFunc(actions, func(act target.Action) bool { return act.Kind != target.Conflict })
		return a.report(newResult(s, blocked))
	}
	if err := target.Apply(actions); err != nil {
		return err
	}
	if err := a.save(s); err != nil {
		return err
	}
	return a.report(newResult(s, actions))
}

func (a *app) removeCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "remove <name>...",
		Short: "Remove skills from this project and uninstall them",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, names []string) error {
			s, err := a.scope(global)
			if err != nil {
				return err
			}
			for _, name := range names {
				i := slices.Index(s.skills, name)
				if i < 0 {
					return fmt.Errorf("%s is not listed in %s", name, s.file())
				}
				s.skills = slices.Delete(s.skills, i, i+1)
			}
			return a.change(s, names, force)
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "remove from your global skills")
	cmd.Flags().BoolVar(&force, "force", false, "remove an installed copy even if it was edited")
	return cmd
}

// sync makes one scope's installed skills match its list.
func (a *app) sync(s *scope, force bool) (result, error) {
	actions, err := a.plan(s, nil, force)
	if err == nil {
		err = target.Apply(actions)
	}
	return newResult(s, actions), err
}

func (a *app) syncCmd() *cobra.Command {
	var global, force bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Make the installed skills match " + config.ProjectFile,
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			s, err := a.scope(global)
			if err != nil {
				return err
			}
			if !s.exists {
				return fmt.Errorf("no %s here; add a skill with: skl add <name>", config.ProjectFile)
			}
			r, err := a.sync(s, force)
			if err != nil {
				return err
			}
			return a.report(r)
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
			if err := a.needSources(); err != nil {
				return err
			}
			var failed []error
			for _, src := range a.machine.Sources {
				if err := a.git().Pull(a.sourceDir(src)); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", src.ID, err))
				}
			}
			if len(failed) > 0 {
				return fmt.Errorf("no installed skills were changed: %w", errors.Join(failed...))
			}
			scopes, err := a.updateScopes(false, all)
			if err != nil {
				return err
			}
			var results []result
			var actions []target.Action
			for _, s := range scopes {
				plan, err := a.plan(s, nil, force)
				if err != nil {
					return fmt.Errorf("no installed skills were changed: %s: %w", s.root, err)
				}
				actions = append(actions, plan...)
				results = append(results, newResult(s, plan))
			}
			if err := target.Apply(actions); err != nil {
				return err
			}
			return a.report(results...)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace or remove installed copies even if they were edited")
	cmd.Flags().BoolVar(&all, "all", false, "include every known project on this machine")
	return cmd
}

func (a *app) updateScopes(globalOnly, all bool) ([]*scope, error) {
	global, err := a.scope(true)
	if err != nil {
		return nil, err
	}
	scopes := []*scope{global}
	// Outside a project, updating the global skills is all there is to do.
	if _, err := config.FindProject(a.cwd, a.home); !globalOnly && err == nil {
		project, err := a.scope(false)
		if err != nil {
			return nil, err
		}
		if project.exists {
			scopes = append(scopes, project)
		}
	}
	if all {
		roots, err := a.projects()
		if err != nil {
			return nil, err
		}
		for _, root := range roots {
			if !filepath.IsAbs(root) || slices.ContainsFunc(scopes, func(s *scope) bool { return s.root == root }) {
				continue
			}
			real, err := filepath.EvalSymlinks(root)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if real != root {
				continue
			}
			project, err := a.projectScope(root)
			if err != nil {
				return nil, err
			}
			if project.exists {
				scopes = append(scopes, project)
			}
		}
	}
	// A folder shared by separate projects would receive conflicting plans.
	owners := map[string]string{}
	for _, s := range scopes {
		folders, err := target.Folders(s.root, s.global, s.agents, nil)
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			if owner, exists := owners[f.Path]; exists && owner != s.root {
				return nil, fmt.Errorf("shared skills folder %s belongs to both %s and %s", f.Path, owner, s.root)
			}
			if all && !s.global {
				rel, err := filepath.Rel(s.root, f.Path)
				if err != nil || !filepath.IsLocal(rel) || rel == "." {
					return nil, fmt.Errorf("skills folder %s points outside the project’s skills area in %s; review the link before using --all", f.Path, s.root)
				}
			}
			owners[f.Path] = s.root
		}
	}
	return scopes, nil
}

func (a *app) projects() ([]string, error) {
	var roots []string
	err := config.ReadJSON(filepath.Join(a.home, ".skilllab", "projects.json"), &roots, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return roots, err
}

func (a *app) remember(root string) error {
	roots, err := a.projects()
	if err != nil || slices.Contains(roots, root) {
		return err
	}
	return config.WriteJSON(filepath.Join(a.home, ".skilllab", "projects.json"), append(roots, root))
}

package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

var errSkillNotFound = errors.New("skill not found")

type scope struct {
	global  bool
	root    string
	exists  bool
	sources []string
	agents  []string
	skills  []string
}

func (s *scope) kind() string {
	if s.global {
		return "global"
	}
	return "project"
}

func (s *scope) listName() string {
	if s.global {
		return "your global skills"
	}
	return config.ProjectFile
}

func (s *scope) addSkill(name string) {
	if !slices.Contains(s.skills, name) {
		s.skills = append(s.skills, name)
	}
}

func (s *scope) removeSkill(name string) (removed bool) {
	position := slices.Index(s.skills, name)
	if position < 0 {
		return false
	}
	s.skills = slices.Delete(s.skills, position, position+1)
	return true
}

func (a *app) scopeFor(global bool) (*scope, error) {
	if global {
		return a.globalScope(), nil
	}
	root, err := config.FindProject(a.cwd, a.home)
	if err != nil {
		return nil, err
	}
	return a.projectScope(root)
}

func (a *app) globalScope() *scope {
	return &scope{
		global:  true,
		root:    a.home,
		exists:  true,
		sources: a.sourceIDs(),
		agents:  a.machine.Agents,
		skills:  a.machine.Skills,
	}
}

func (a *app) projectScope(root string) (*scope, error) {
	project, exists, err := config.LoadProject(root, a.machine.Agents)
	if err != nil {
		return nil, err
	}
	return &scope{root: root, exists: exists, sources: project.Sources, agents: project.Agents, skills: project.Skills}, nil
}

func (a *app) saveScope(s *scope) error {
	if s.global {
		a.machine.Agents, a.machine.Skills = s.agents, s.skills
		return a.machine.Save(a.home)
	}
	project := &config.Project{Sources: s.sources, Agents: s.agents, Skills: s.skills}
	return project.Save(s.root)
}

func (a *app) scopesInUse(globalOnly, includeAllProjects bool) ([]*scope, error) {
	scopes := []*scope{a.globalScope()}
	if root, err := config.FindProject(a.cwd, a.home); err == nil && !globalOnly {
		if scopes, err = a.appendProject(scopes, root); err != nil {
			return nil, err
		}
	}
	if includeAllProjects {
		roots, err := config.LoadKnownProjects(a.home)
		if err != nil {
			return nil, err
		}
		for _, root := range roots {
			if !filepath.IsAbs(root) || slices.ContainsFunc(scopes, func(s *scope) bool { return s.root == root }) {
				continue
			}
			if unmoved, err := isUnmovedFolder(root); err != nil {
				return nil, err
			} else if !unmoved {
				continue
			}
			if scopes, err = a.appendProject(scopes, root); err != nil {
				return nil, err
			}
		}
	}
	return scopes, rejectSharedFolders(scopes, includeAllProjects)
}

func (a *app) appendProject(scopes []*scope, root string) ([]*scope, error) {
	project, err := a.projectScope(root)
	if err != nil || !project.exists {
		return scopes, err
	}
	return append(scopes, project), nil
}

func (a *app) rememberProject(root string) error {
	roots, err := config.LoadKnownProjects(a.home)
	if err != nil || slices.Contains(roots, root) {
		return err
	}
	return config.SaveKnownProjects(a.home, append(roots, root))
}

func rejectSharedFolders(scopes []*scope, mustStayInsideProject bool) error {
	ownerByPath := map[string]string{}
	for _, s := range scopes {
		folders, err := target.Folders(s.root, s.global, s.agents, nil)
		if err != nil {
			return err
		}
		for _, folder := range folders {
			if owner, taken := ownerByPath[folder.Path]; taken && owner != s.root {
				return fmt.Errorf("shared skills folder %s belongs to both %s and %s", folder.Path, owner, s.root)
			}
			if mustStayInsideProject && !s.global && !isInside(s.root, folder.Path) {
				return fmt.Errorf("skills folder %s points outside the project’s skills area in %s; review the link before using --all", folder.Path, s.root)
			}
			ownerByPath[folder.Path] = s.root
		}
	}
	return nil
}

func (a *app) findSkill(name string, sourceIDs []string) (target.WantedSkill, error) {
	return a.findSkillIn(a.home, name, sourceIDs)
}

func (a *app) findSkillIn(baseDir, name string, sourceIDs []string) (target.WantedSkill, error) {
	var found target.WantedSkill
	if err := skill.ValidateName(name); err != nil {
		return found, err
	}
	for _, id := range sourceIDs {
		src, err := a.findSource(id)
		if err != nil {
			return found, err
		}
		dir, exists := source.SkillDir(source.Dir(baseDir, src), name)
		if !exists || dir == found.Dir {
			continue
		}
		if found.Dir != "" {
			return found, fmt.Errorf("both %s and %s have a skill named %q; keep only one of them in \"sources\", or rename one skill", found.Source, src.ID, name)
		}
		found = target.WantedSkill{Dir: dir, Source: src.ID}
	}
	if found.Dir == "" {
		return found, fmt.Errorf("%w: %q in %s; run skl update to get new skills, or skl list to see them all", errSkillNotFound, name, strings.Join(sourceIDs, ", "))
	}
	loaded, err := skill.Load(found.Dir)
	if err != nil {
		return found, err
	}
	found.Agents = loaded.Agents
	return found, nil
}

func (a *app) findSkillToAdd(name string, s *scope, sourceAddress string) (target.WantedSkill, error) {
	if sourceAddress != "" {
		return a.findSkill(name, []string{sourceAddress})
	}
	if len(s.sources) > 0 {
		found, err := a.findSkill(name, s.sources)
		if !errors.Is(err, errSkillNotFound) {
			return found, err
		}
	}
	everySource := a.sourceIDs()
	found, err := a.findSkill(name, everySource)
	if err != nil && !errors.Is(err, errSkillNotFound) && len(everySource) > 1 {
		err = fmt.Errorf("%w; or choose one with --source", err)
	}
	return found, err
}

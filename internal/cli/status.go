package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

type skillStatus struct {
	Skill       string        `json:"skill"`
	Scope       string        `json:"scope"`
	Path        string        `json:"path"`
	Source      string        `json:"source,omitempty"`
	Status      target.Status `json:"status"`
	LastChanged string        `json:"last_changed,omitempty"`
}

func (a *app) statusCmd() *cobra.Command {
	var global, all bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Compare global and project skills with the remote without installing changes",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.requireSources(); err != nil {
				return err
			}
			scopes, err := a.scopesInUse(global, all)
			if err != nil {
				return err
			}
			statuses, err := a.compareWithRemote(scopes)
			if err != nil {
				return err
			}
			a.print(map[string]any{"skills": statuses}, func() { a.printStatuses(statuses) })
			return nil
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "check only global skills")
	cmd.Flags().BoolVar(&all, "all", false, "include every known project on this machine")
	cmd.MarkFlagsMutuallyExclusive("global", "all")
	return cmd
}

func (a *app) printStatuses(statuses []skillStatus) {
	if len(statuses) == 0 {
		a.printf("No skills configured.\n")
	}
	for _, s := range statuses {
		label := strings.ReplaceAll(string(s.Status), "_", " ")
		a.printf("%-15s  %-7s  %s  %s\n", label, s.Scope, withoutControlCharacters(a.shortPath(s.Path)), s.LastChanged)
	}
}

func (a *app) compareWithRemote(scopes []*scope) ([]skillStatus, error) {
	remoteBase, err := os.MkdirTemp("", "skl-status-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(remoteBase)

	statuses := []skillStatus{}
	for _, s := range scopes {
		if len(s.skills) > 0 {
			if err := a.cloneSources(s.sources, remoteBase); err != nil {
				return nil, err
			}
		}
		scopeStatuses, err := a.scopeStatuses(s, remoteBase)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, scopeStatuses...)
	}
	return statuses, nil
}

func (a *app) cloneSources(ids []string, baseDir string) error {
	for _, id := range ids {
		src, err := a.findSource(id)
		if err != nil {
			return err
		}
		if err := a.git().Clone(src, source.Dir(baseDir, src)); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) scopeStatuses(s *scope, remoteBase string) ([]skillStatus, error) {
	wanted := map[string]target.WantedSkill{}
	lastChanged := map[string]string{}
	for _, name := range s.skills {
		found, err := a.findRemoteSkill(name, s.sources, remoteBase)
		if err != nil {
			return nil, err
		}
		wanted[name] = found
		if lastChanged[name], err = a.lastChange(name, found.Source, remoteBase); err != nil {
			return nil, err
		}
	}
	folders, err := target.Folders(s.root, s.global, s.agents, wanted)
	if err != nil {
		return nil, err
	}

	var statuses []skillStatus
	for _, name := range s.skills {
		for _, folder := range folders {
			remote, isWanted := folder.Wanted[name]
			if !isWanted {
				continue
			}
			path := filepath.Join(folder.Path, name)
			status, err := a.installedStatus(path, name, remote)
			if err != nil {
				return nil, err
			}
			statuses = append(statuses, skillStatus{
				Skill: name, Scope: s.kind(), Path: path, Source: remote.Source, Status: status, LastChanged: lastChanged[name],
			})
		}
	}
	removals, err := removalStatuses(s, folders)
	return append(statuses, removals...), err
}

func (a *app) findRemoteSkill(name string, sourceIDs []string, remoteBase string) (target.WantedSkill, error) {
	found, err := a.findSkillIn(remoteBase, name, sourceIDs)
	if !errors.Is(err, errSkillNotFound) {
		return found, err
	}
	local, err := a.findSkill(name, sourceIDs)
	if err != nil && !errors.Is(err, errSkillNotFound) {
		return local, err
	}
	local.Dir = ""
	return local, nil
}

func (a *app) lastChange(name, sourceID string, remoteBase string) (string, error) {
	if sourceID == "" {
		return "", nil
	}
	src, err := a.findSource(sourceID)
	if err != nil {
		return "", err
	}
	return a.git().LastChange(source.Dir(remoteBase, src), name)
}

func (a *app) installedStatus(path, name string, remote target.WantedSkill) (target.Status, error) {
	status, err := target.Compare(path, remote.Dir)
	if err != nil || status != target.OutOfDate {
		return status, err
	}
	src, err := a.findSource(remote.Source)
	if err != nil {
		return "", err
	}
	localRepo := a.sourceDir(src)
	localSkill, exists := source.SkillDir(localRepo, name)
	if !exists {
		return status, nil
	}
	hasDraft, err := a.git().HasUncommittedChanges(localRepo, name)
	if err != nil || !hasDraft {
		return status, err
	}
	draftStatus, err := target.Compare(path, localSkill)
	if draftStatus == target.UpToDate {
		status = target.Unpublished
	}
	return status, err
}

func removalStatuses(s *scope, folders []*target.Folder) ([]skillStatus, error) {
	removals, err := target.PlanRemovals(folders)
	if err != nil {
		return nil, err
	}
	var statuses []skillStatus
	for _, removal := range removals {
		status := target.PendingRemoval
		if removal.Kind == target.Conflict {
			status = target.Edited
		}
		statuses = append(statuses, skillStatus{Skill: removal.Skill, Scope: s.kind(), Path: removal.Path, Status: status})
	}
	return statuses, nil
}

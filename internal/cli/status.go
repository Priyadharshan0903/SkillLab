package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

type skillStatus struct {
	Skill       string `json:"skill"`
	Scope       string `json:"scope"`
	Path        string `json:"path"`
	Source      string `json:"source,omitempty"`
	Status      string `json:"status"`
	LastChanged string `json:"last_changed,omitempty"`
}

func (a *app) statusCmd() *cobra.Command {
	var global, all bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Compare global and project skills with the remote without installing changes",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.needSources(); err != nil {
				return err
			}
			scopes, err := a.updateScopes(global, all)
			if err != nil {
				return err
			}
			tmp, err := os.MkdirTemp("", "skl-status-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(tmp)
			snapshot := func(src config.Source) string { return source.Dir(tmp, src) }
			rows := []skillStatus{}
			for _, s := range scopes {
				for _, id := range s.sources {
					if len(s.skills) == 0 {
						break
					}
					src, err := a.findSource(id)
					if err != nil {
						return err
					}
					if err := a.git().Clone(src, snapshot(src)); err != nil {
						return err
					}
				}
				items, err := a.checkSkills(s, snapshot)
				if err != nil {
					return err
				}
				rows = append(rows, items...)
			}
			a.print(map[string]any{"skills": rows}, func() {
				if len(rows) == 0 {
					a.printf("No skills configured.\n")
				}
				for _, row := range rows {
					a.printf("%-15s  %-7s  %s  %s\n", strings.ReplaceAll(row.Status, "_", " "), row.Scope, plain(a.short(row.Path)), row.LastChanged)
				}
			})
			return nil
		},
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "check only global skills")
	cmd.Flags().BoolVar(&all, "all", false, "include every known project on this machine")
	cmd.MarkFlagsMutuallyExclusive("global", "all")
	return cmd
}

func (a *app) checkSkills(s *scope, snapshot func(config.Source) string) ([]skillStatus, error) {
	wanted := map[string]target.Wanted{}
	dates := map[string]string{}
	for _, name := range s.skills {
		w, err := a.resolveIn(name, s.sources, snapshot)
		if errors.Is(err, errNotFound) {
			// Preserve the old agent restrictions and source when a skill disappears.
			w, err = a.resolve(name, s.sources)
			if err != nil && !errors.Is(err, errNotFound) {
				return nil, err
			}
			w.Dir = ""
		} else if err != nil {
			return nil, err
		}
		wanted[name] = w
		if w.Source != "" {
			src, err := a.findSource(w.Source)
			if err != nil {
				return nil, err
			}
			date, err := a.git().LastChange(snapshot(src), name)
			if err != nil {
				return nil, err
			}
			dates[name] = date
		}
	}
	folders, err := target.Folders(s.root, s.global, s.agents, wanted)
	if err != nil {
		return nil, err
	}
	scopeName := "project"
	if s.global {
		scopeName = "global"
	}
	var rows []skillStatus
	for _, name := range s.skills {
		for _, folder := range folders {
			w, ok := folder.Want[name]
			if !ok {
				continue
			}
			path := filepath.Join(folder.Path, name)
			state, err := target.Compare(path, w.Dir)
			if err != nil {
				return nil, err
			}
			if state == "out_of_date" {
				// An installed copy can match an unpublished edit in the local library.
				src, err := a.findSource(w.Source)
				if err != nil {
					return nil, err
				}
				repo := a.sourceDir(src)
				if local, ok := source.SkillDir(repo, name); ok {
					dirty, err := a.git().SkillModified(repo, name)
					if err != nil {
						return nil, err
					}
					if dirty {
						match, err := target.Compare(path, local)
						if err != nil {
							return nil, err
						}
						if match == "up_to_date" {
							state = "unpublished"
						}
					}
				}
			}
			rows = append(rows, skillStatus{Skill: name, Scope: scopeName, Path: path, Source: w.Source, Status: state, LastChanged: dates[name]})
		}
	}
	extras, err := target.PendingRemovals(folders)
	if err != nil {
		return nil, err
	}
	for _, act := range extras {
		state := "pending_removal"
		if act.Kind == target.Conflict {
			state = "edited"
		}
		rows = append(rows, skillStatus{Skill: act.Skill, Scope: scopeName, Path: act.Path, Status: state})
	}
	return rows, nil
}

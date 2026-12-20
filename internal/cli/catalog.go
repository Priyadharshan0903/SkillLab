package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const catalogStart = " [SkillLab triggers: use this skill for these requests even if you can answer directly. "

var triggerPhrase = regexp.MustCompile(`^[\pL\pN][\pL\pN ,.'+#?!’-]{0,79}$`)

// Only explicit phrases go into the always-visible description. Keep the
// catalogue in the source so installs use the normal hash and conflict checks.
func catalogDescription(entries []index.Entry) (string, error) {
	var base string
	owners := map[string]string{}
	var routes []string
	for _, e := range entries {
		if e.Name == "skilllab" {
			base = e.Description
			continue
		}
		for _, raw := range e.Triggers {
			phrase := strings.Join(strings.Fields(raw), " ")
			if !triggerPhrase.MatchString(phrase) {
				return "", fmt.Errorf("%s: use a short plain trigger phrase (up to 80 characters): %q", e.Name, raw)
			}
			key := strings.ToLower(phrase)
			if prev, ok := owners[key]; ok {
				if prev != e.Name {
					return "", fmt.Errorf("trigger %q belongs to both %s and %s", phrase, prev, e.Name)
				}
				continue
			}
			owners[key] = e.Name
			routes = append(routes, strconv.Quote(phrase)+" → "+e.Name)
		}
	}
	if base == "" {
		return "", errors.New("this repo needs skills/skilllab/SKILL.md to advertise triggers")
	}
	if before, after, ok := strings.Cut(base, catalogStart); ok {
		if !strings.HasSuffix(after, "]") || strings.Count(after, "]") != 1 {
			return "", errors.New("edited catalogue suffix in skilllab description; move custom text before the catalogue")
		}
		base = before
	}
	if len(routes) > 0 {
		slices.Sort(routes)
		base += catalogStart + strings.Join(routes, ", ") + "]"
	}
	if len([]rune(base)) > 1024 {
		return "", errors.New("skilllab description exceeds 1024 characters; shorten it or remove some triggers")
	}
	return base, nil
}

func (a *app) catalogCmd() *cobra.Command {
	var ref string
	var write bool
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "Preview the trigger phrases in the SkillLab skill description",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			repo, err := a.skillsRepo(ref)
			if err != nil {
				return err
			}
			info, err := os.Lstat(filepath.Join(repo, "skills"))
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return errors.New("skills must be a real directory")
			}
			idx, err := index.Build(repo, target.Agents())
			if err != nil {
				return err
			}
			desc, err := catalogDescription(idx.Skills)
			if err != nil {
				return err
			}
			dir := filepath.Join(repo, "skills", "skilllab")
			meta, err := skill.Load(dir)
			if err != nil {
				return err
			}
			changed := meta.Description != desc
			if write {
				path := filepath.Join(repo, index.FileName)
				if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
					return fmt.Errorf("%s must be a regular file", path)
				} else if err != nil && !os.IsNotExist(err) {
					return err
				}
				if changed {
					if err := skill.SetDescription(dir, desc); err != nil {
						return err
					}
					idx, err = index.Build(repo, target.Agents())
					if err != nil {
						return err
					}
				}
				if _, err = index.Save(repo, idx); err != nil {
					return err
				}
			}
			a.print(map[string]any{"description": desc, "path": filepath.Join(dir, skill.FileName), "changed": changed, "written": write && changed}, func() {
				a.printf("%s\n", plain(desc))
				if write {
					a.printf("Catalogue ready. Run skl sync -g to refresh installed copies.\n")
				}
			})
			return nil
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "update the source skilllab description and rebuild index.json")
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	return cmd
}

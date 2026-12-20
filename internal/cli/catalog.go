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

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	catalogStart         = " [SkillLab triggers: use this skill for these requests even if you can answer directly. "
	catalogEnd           = "]"
	maxDescriptionLength = 1024
)

var triggerPattern = regexp.MustCompile(`^[\pL\pN][\pL\pN ,.'+#?!’-]{0,79}$`)

func (a *app) catalogCmd() *cobra.Command {
	var sourceAddress string
	var write bool
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "Preview the trigger phrases in the SkillLab skill description",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			repo, err := a.skillsRepo(sourceAddress)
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
			built, err := index.Build(repo, target.Agents())
			if err != nil {
				return err
			}
			description, changed, err := catalogDescription(built.Skills)
			if err != nil {
				return err
			}
			dir := filepath.Join(repo, "skills", librarySkill)
			if write {
				if err := writeCatalog(repo, dir, description, changed); err != nil {
					return err
				}
			}
			a.print(map[string]any{
				"description": description,
				"path":        filepath.Join(dir, skill.FileName),
				"changed":     changed,
				"written":     write && changed,
			}, func() {
				a.printf("%s\n", withoutControlCharacters(description))
				if write {
					a.printf("Catalogue ready. Run skl sync -g to refresh installed copies.\n")
				}
			})
			return nil
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "update the source skilllab description and rebuild index.json")
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	return cmd
}

func writeCatalog(repo, skillDir, description string, changed bool) error {
	indexPath := filepath.Join(repo, index.FileName)
	if fileio.Exists(indexPath) && !isFileNotLink(indexPath) {
		return fmt.Errorf("%s must be a regular file", indexPath)
	}
	if changed {
		if err := skill.SetDescription(skillDir, description); err != nil {
			return err
		}
	}
	return rebuildIndex(repo)
}

func catalogDescription(entries []index.Entry) (description string, changed bool, err error) {
	routes, err := triggerRoutes(entries)
	if err != nil {
		return "", false, err
	}
	position := slices.IndexFunc(entries, func(entry index.Entry) bool { return entry.Name == librarySkill })
	if position < 0 {
		return "", false, errors.New("this repo needs skills/skilllab/SKILL.md to advertise triggers")
	}
	current := entries[position].Description
	if description, err = withoutCatalog(current); err != nil {
		return "", false, err
	}
	if len(routes) > 0 {
		description += catalogStart + strings.Join(routes, ", ") + catalogEnd
	}
	if len([]rune(description)) > maxDescriptionLength {
		return "", false, errors.New("skilllab description exceeds 1024 characters; shorten it or remove some triggers")
	}
	return description, description != current, nil
}

func withoutCatalog(description string) (string, error) {
	customText, catalog, hasCatalog := strings.Cut(description, catalogStart)
	if hasCatalog && (!strings.HasSuffix(catalog, catalogEnd) || strings.Count(catalog, catalogEnd) != 1) {
		return "", errors.New("edited catalogue suffix in skilllab description; move custom text before the catalogue")
	}
	return customText, nil
}

func triggerRoutes(entries []index.Entry) ([]string, error) {
	skillByTrigger := map[string]string{}
	var routes []string
	for _, entry := range entries {
		if entry.Name == librarySkill {
			continue
		}
		for _, trigger := range entry.Triggers {
			phrase := strings.Join(strings.Fields(trigger), " ")
			if !triggerPattern.MatchString(phrase) {
				return nil, fmt.Errorf("%s: use a short plain trigger phrase (up to 80 characters): %q", entry.Name, trigger)
			}
			owner, taken := skillByTrigger[strings.ToLower(phrase)]
			if taken && owner != entry.Name {
				return nil, fmt.Errorf("trigger %q belongs to both %s and %s", phrase, owner, entry.Name)
			}
			if taken {
				continue
			}
			skillByTrigger[strings.ToLower(phrase)] = entry.Name
			routes = append(routes, strconv.Quote(phrase)+" → "+entry.Name)
		}
	}
	slices.Sort(routes)
	return routes, nil
}

package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/examples"
	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

// metaSkill teaches agents to search the library with skl.
const metaSkill = "skilllab"

func (a *app) setupCmd() *cobra.Command {
	var force, hook, claudeMD bool
	var ref string
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Teach your agents to find skills in your library",
		Long: "Installs the skilllab skill for every project on this machine. It tells your agents\n" +
			"to search your library with skl when they need a skill they don't have.\n" +
			"If your library doesn't have the skill yet, setup adds it there first.\n" +
			"Run it again after \"brew upgrade skl\" to refresh what it installed.",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.needSources(); err != nil {
				return err
			}
			s, err := a.scope(true)
			if err != nil {
				return err
			}
			if len(s.agents) == 0 {
				return fmt.Errorf("no agents are turned on; choose some of %s with: skl agents --global <name>...", strings.Join(target.Agents(), ", "))
			}
			if (hook || claudeMD) && !slices.Contains(s.agents, "claude-code") {
				return errors.New("--hook and --claude-md are for Claude Code, which isn't turned on; run: skl agents --global claude-code " + strings.Join(s.agents, " "))
			}
			if hook {
				if err := a.setupHook(); err != nil {
					return err
				}
			}
			if claudeMD {
				if err := a.setupClaudeMD(); err != nil {
					return err
				}
			}
			created := false
			if _, err := a.locate(metaSkill, s, ref); errors.Is(err, errNotFound) {
				if created, err = a.createMetaSkill(ref); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if !slices.Contains(s.skills, metaSkill) {
				s.skills = append(s.skills, metaSkill)
			}
			if err := a.change(s, []string{metaSkill}, force); err != nil {
				return err
			}
			if !a.json {
				if created {
					a.printf("Added %s to your library. To use it on your other machines, run: skl push\n", metaSkill)
				}
				a.printf("Start a new agent session to use it.\n")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an installed copy even if it was edited")
	cmd.Flags().BoolVar(&hook, "hook", false, "also add a Claude Code session hook that tells agents about skl")
	cmd.Flags().BoolVar(&claudeMD, "claude-md", false, "also add a short note about skl to Claude Code's CLAUDE.md")
	cmd.Flags().StringVar(&ref, "source", "", "skills repo to use, if you have several")
	return cmd
}

// createMetaSkill adds the built-in skill to a library, and reports whether it
// had to. It pulls first, because another machine may have published one already.
func (a *app) createMetaSkill(ref string) (bool, error) {
	var src config.Source
	switch {
	case ref != "":
		var err error
		if src, err = a.findSource(ref); err != nil {
			return false, err
		}
	case len(a.machine.Sources) > 1:
		return false, errors.New("you have several skills repos; choose one with --source")
	default:
		src = a.machine.Sources[0]
	}
	repo := a.sourceDir(src)
	if err := a.git().Pull(repo); err != nil {
		return false, fmt.Errorf("couldn't check whether your skills repo already has %s: %w", metaSkill, err)
	}
	if _, ok := source.SkillDir(repo, metaSkill); ok {
		return false, nil
	}
	dir := filepath.Join(repo, "skills", metaSkill)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return false, err
	}
	if err := os.Mkdir(dir, 0o755); errors.Is(err, os.ErrExist) {
		return false, fmt.Errorf("%s exists but has no %s; fix or delete it first", a.short(dir), skill.FileName)
	} else if err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dir, skill.FileName), examples.SkillLab, 0o644)
}

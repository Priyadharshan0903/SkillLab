package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/skill"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	importAdded     = "added"
	importReplaced  = "replaced"
	importUnchanged = "unchanged"
)

type importedSkill struct {
	Name   string   `json:"name"`
	Action string   `json:"action"`
	Path   string   `json:"path"`
	Files  []string `json:"files"`

	copyFrom string
}

func (a *app) importCmd() *cobra.Command {
	var sourceAddress string
	var force, allowSecrets bool
	cmd := &cobra.Command{
		Use:   "import <folder>...",
		Short: "Copy skill folders you already have into your skills repo",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, folders []string) error {
			repo, err := a.skillsRepo(sourceAddress)
			if err != nil {
				return err
			}
			imports, err := planImports(folders, repo, force, allowSecrets)
			if err != nil {
				return err
			}
			if err := copyImports(imports, filepath.Join(repo, "skills")); err != nil {
				return err
			}
			a.print(map[string]any{"repo": repo, "skills": imports}, func() { a.printImports(imports) })
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	cmd.Flags().BoolVar(&force, "force", false, "replace a skill that is already in the skills repo")
	cmd.Flags().BoolVar(&allowSecrets, "allow-secrets", false, "import files even if they look like credentials")
	return cmd
}

func planImports(folders []string, repo string, force, allowSecrets bool) ([]importedSkill, error) {
	var imports []importedSkill
	for _, folder := range folders {
		planned, err := planImport(folder, repo, force)
		if err != nil {
			return nil, err
		}
		if !allowSecrets {
			if err := rejectSecrets(planned.copyFrom); err != nil {
				return nil, fmt.Errorf("nothing was imported: %w", err)
			}
		}
		if slices.ContainsFunc(imports, func(other importedSkill) bool { return other.Name == planned.Name }) {
			return nil, fmt.Errorf("two of these folders have a skill named %q", planned.Name)
		}
		imports = append(imports, planned)
	}
	return imports, nil
}

func planImport(folder, repo string, force bool) (importedSkill, error) {
	absolutePath, err := filepath.Abs(folder)
	if err != nil {
		return importedSkill{}, err
	}
	from, err := filepath.EvalSymlinks(absolutePath)
	if errors.Is(err, fs.ErrNotExist) {
		return importedSkill{}, fmt.Errorf("%s doesn't exist", folder)
	}
	if err != nil {
		return importedSkill{}, err
	}
	if fileio.Exists(filepath.Join(from, skill.LauncherFile)) {
		return importedSkill{}, fmt.Errorf("%s is a launcher that skl link made, not the skill itself; edit the skill in your library instead", folder)
	}
	loaded, err := skill.LoadFromAnyFolder(from)
	if errors.Is(err, fs.ErrNotExist) {
		return importedSkill{}, fmt.Errorf("%s is not a skill folder: it has no %s", folder, skill.FileName)
	}
	if err != nil {
		return importedSkill{}, err
	}
	files, err := skill.Files(from)
	if err != nil {
		return importedSkill{}, err
	}
	planned := importedSkill{Name: loaded.Name, Path: filepath.Join(repo, "skills", loaded.Name), Files: files, copyFrom: from}
	planned.Action, err = importAction(planned, force)
	return planned, err
}

func importAction(planned importedSkill, force bool) (string, error) {
	if _, err := os.Lstat(planned.Path); errors.Is(err, fs.ErrNotExist) {
		return importAdded, nil
	} else if err != nil {
		return "", err
	}
	newHash, err := skill.Hash(planned.copyFrom)
	if err != nil {
		return "", err
	}
	if libraryHash, err := skill.Hash(planned.Path); err == nil && libraryHash == newHash {
		return importUnchanged, nil
	}
	if !force {
		return "", fmt.Errorf("your skills repo already has a different %s; use --force to replace it", planned.Name)
	}
	return importReplaced, nil
}

func copyImports(imports []importedSkill, skillsDir string) error {
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		return err
	}
	for _, planned := range imports {
		if planned.Action == importUnchanged {
			continue
		}
		if err := skill.Replace(planned.copyFrom, planned.Path, skillsDir, nil); err != nil {
			return fmt.Errorf("%s: %w", planned.Name, err)
		}
	}
	return nil
}

func (a *app) printImports(imports []importedSkill) {
	for _, imported := range imports {
		a.printf("%-9s  %s\n", imported.Action, a.shortPath(imported.Path))
		for _, file := range imported.Files {
			a.printf("           %s\n", withoutControlCharacters(file))
		}
	}
	a.printf("Check the files above, then publish with: skl push\n")
}

func (a *app) pushCmd() *cobra.Command {
	var sourceAddress, message string
	var allowSecrets, dryRun bool
	cmd := &cobra.Command{
		Use:   "push [name]...",
		Short: "Rebuild index.json, then commit and push your skills, or only the ones you name",
		Args:  cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, names []string) error {
			repo, err := a.skillsRepo(sourceAddress)
			if err != nil {
				return err
			}
			changed, err := a.git().ChangedSkills(repo)
			if err != nil {
				return err
			}
			names = uniqueNames(names)
			if err := a.checkNamesToPush(repo, names, changed); err != nil {
				return fmt.Errorf("nothing was pushed: %w", err)
			}
			publishing, leftOut := changed, []string{}
			if len(names) > 0 {
				publishing = names
				leftOut = slices.DeleteFunc(slices.Clone(changed), func(name string) bool { return slices.Contains(names, name) })
			}
			if dryRun {
				a.printPushPreview(repo, publishing, leftOut)
				return nil
			}
			if len(names) == 0 {
				if err := checkReadyToPublish(repo, allowSecrets); err != nil {
					return fmt.Errorf("nothing was pushed: %w", err)
				}
				if err := a.pullAndReindex(repo); err != nil {
					return err
				}
			} else {
				if err := checkSkillsReadyToPublish(repo, names, allowSecrets); err != nil {
					return fmt.Errorf("nothing was pushed: %w", err)
				}
				if err := a.pullAndIndexNamed(repo, names); err != nil {
					return err
				}
			}
			var changedSkills []string
			if len(names) == 0 {
				changedSkills, err = a.git().Commit(repo, message)
			} else {
				changedSkills, err = a.git().CommitSkills(repo, message, names)
			}
			if err != nil {
				return err
			}
			pushed, err := a.git().Push(repo)
			if err != nil {
				return fmt.Errorf("your changes are committed on this machine but not pushed; run skl push again: %w", err)
			}
			a.refreshLaunchers()
			editedCopies := []string{}
			var hint string
			if !pushed {
				_, edited := a.installedCopies()
				for _, action := range edited {
					editedCopies = append(editedCopies, action.Path)
				}
				hint = a.editedCopiesHint(edited)
			}
			a.print(map[string]any{"repo": repo, "skills": append([]string{}, changedSkills...), "pushed": pushed, "edited_copies": editedCopies, "left_out": leftOut}, func() {
				switch {
				case !pushed:
					a.printf("Nothing to push.\n%s", hint)
				case len(changedSkills) == 0:
					a.printf("Pushed.\n")
				default:
					a.printf("Pushed: %s\nRun skl update to refresh installed copies.\n", withoutControlCharacters(strings.Join(changedSkills, ", ")))
				}
				a.printLeftOut(leftOut)
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	cmd.Flags().StringVarP(&message, "message", "m", "", "commit message")
	cmd.Flags().BoolVar(&allowSecrets, "allow-secrets", false, "push files even if they look like credentials")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be published, and change nothing")
	return cmd
}

func uniqueNames(names []string) []string {
	var unique []string
	for _, name := range names {
		if !slices.Contains(unique, name) {
			unique = append(unique, name)
		}
	}
	return unique
}

// checkNamesToPush makes sure each named skill is in the library, or was and
// has been deleted here, and has something to publish.
func (a *app) checkNamesToPush(repo string, names, changed []string) error {
	for _, name := range names {
		if err := skill.ValidateName(name); err != nil {
			return err
		}
		_, exists := source.SkillDir(repo, name)
		if !exists && !a.git().InHead(repo, name) {
			return fmt.Errorf("your library has no skill named %q; see skl list", name)
		}
		if !slices.Contains(changed, name) {
			return fmt.Errorf("%s has no changes to publish", name)
		}
	}
	return nil
}

// checkSkillsReadyToPublish checks only the named skills, so a broken draft
// of another skill doesn't stop a finished one.
func checkSkillsReadyToPublish(repo string, names []string, allowSecrets bool) error {
	var problems []error
	for _, name := range names {
		dir, exists := source.SkillDir(repo, name)
		if !exists {
			continue
		}
		if err := index.CheckSkill(dir, target.Agents()); err != nil {
			problems = append(problems, err)
			continue
		}
		if !allowSecrets {
			if err := rejectSecrets(dir); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			}
		}
	}
	return errors.Join(problems...)
}

// pullAndIndexNamed pulls, then builds index.json from what will be published:
// the last commit with the named skills as they are here. Other edits stay out
// of it, so the index never lists a skill that wasn't published.
func (a *app) pullAndIndexNamed(repo string, names []string) error {
	if err := a.git().RestoreIndex(repo); err != nil {
		return err
	}
	if err := a.git().Pull(repo); err != nil {
		return fmt.Errorf("nothing was pushed; if this repo and the remote have both changed, combine them with git pull in %s: %w", a.shortPath(repo), err)
	}
	parent, err := os.MkdirTemp("", "skl-publish-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(parent)
	published := filepath.Join(parent, "library")
	if err := a.git().AddWorktree(repo, published); err != nil {
		return err
	}
	defer a.git().RemoveWorktree(repo, published)
	skillsDir := filepath.Join(published, "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		destination := filepath.Join(skillsDir, name)
		dir, exists := source.SkillDir(repo, name)
		if !exists {
			if err := os.RemoveAll(destination); err != nil {
				return err
			}
			continue
		}
		if err := skill.Replace(dir, destination, skillsDir, nil); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	built, err := index.Build(published, target.Agents())
	if err != nil {
		return fmt.Errorf("nothing was pushed: %w", err)
	}
	_, err = index.Save(repo, built)
	return err
}

func (a *app) printPushPreview(repo string, publishing, leftOut []string) {
	a.print(map[string]any{"repo": repo, "skills": append([]string{}, publishing...), "dry_run": true, "left_out": leftOut}, func() {
		if len(publishing) == 0 {
			a.printf("No skill has changes to publish.\n")
		} else {
			a.printf("Would publish: %s\n", withoutControlCharacters(strings.Join(publishing, ", ")))
		}
		a.printLeftOut(leftOut)
		a.printf("Nothing was changed.\n")
	})
}

func (a *app) printLeftOut(leftOut []string) {
	if len(leftOut) > 0 {
		a.printf("Left on this machine, not published: %s\n", withoutControlCharacters(strings.Join(leftOut, ", ")))
	}
}

func checkReadyToPublish(repo string, allowSecrets bool) error {
	if _, err := index.Build(repo, target.Agents()); err != nil {
		return err
	}
	if allowSecrets {
		return nil
	}
	return rejectSecrets(filepath.Join(repo, "skills"))
}

func (a *app) pullAndReindex(repo string) error {
	if err := a.git().RestoreIndex(repo); err != nil {
		return err
	}
	pullErr := a.git().Pull(repo)
	indexErr := rebuildIndex(repo)
	if pullErr != nil {
		return fmt.Errorf("nothing was pushed; if this repo and the remote have both changed, combine them with git pull in %s: %w", a.shortPath(repo), pullErr)
	}
	if indexErr != nil {
		return fmt.Errorf("nothing was pushed: %w", indexErr)
	}
	return nil
}

func rebuildIndex(repo string) error {
	built, err := index.Build(repo, target.Agents())
	if err != nil {
		return err
	}
	_, err = index.Save(repo, built)
	return err
}

func rejectSecrets(dir string) error {
	secrets, err := skill.Secrets(dir)
	if err != nil || len(secrets) == 0 {
		return err
	}
	var list strings.Builder
	for _, secret := range secrets {
		fmt.Fprintf(&list, "\n  %s: %s", withoutControlCharacters(secret.File), secret.Reason)
	}
	return fmt.Errorf("these files look like they hold secrets:%s\nRemove them, or use --allow-secrets if they are safe to share", list.String())
}

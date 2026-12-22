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
	var allowSecrets bool
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Rebuild index.json, then commit and push your skills",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			repo, err := a.skillsRepo(sourceAddress)
			if err != nil {
				return err
			}
			if err := checkReadyToPublish(repo, allowSecrets); err != nil {
				return fmt.Errorf("nothing was pushed: %w", err)
			}
			if err := a.pullAndReindex(repo); err != nil {
				return err
			}
			changedSkills, err := a.git().Commit(repo, message)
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
			a.print(map[string]any{"repo": repo, "skills": append([]string{}, changedSkills...), "pushed": pushed, "edited_copies": editedCopies}, func() {
				switch {
				case !pushed:
					a.printf("Nothing to push.\n%s", hint)
				case len(changedSkills) == 0:
					a.printf("Pushed.\n")
				default:
					a.printf("Pushed: %s\nRun skl update to refresh installed copies.\n", withoutControlCharacters(strings.Join(changedSkills, ", ")))
				}
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&sourceAddress, "source", "", "skills repo to use, if you have several")
	cmd.Flags().StringVarP(&message, "message", "m", "", "commit message")
	cmd.Flags().BoolVar(&allowSecrets, "allow-secrets", false, "push files even if they look like credentials")
	return cmd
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

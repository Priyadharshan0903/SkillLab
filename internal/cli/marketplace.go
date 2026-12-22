package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/index"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

const (
	pluginFolder    = ".claude-plugin"
	pluginFile      = "plugin.json"
	marketplaceFile = "marketplace.json"
	iconFile        = "icon.png"
)

var notPluginName = regexp.MustCompile(`[^a-z0-9]+`)

type pluginManifest struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Version     string       `json:"version"`
	Author      manifestName `json:"author"`
	Icon        string       `json:"icon"`
}

type marketplaceManifest struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Owner       manifestName        `json:"owner"`
	Plugins     []marketplacePlugin `json:"plugins"`
}

type manifestName struct {
	Name string `json:"name"`
}

type marketplacePlugin struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
}

type marketplaceOptions struct {
	sourceAddress, name, owner string
	force, yes, dryRun         bool
}

func (a *app) marketplaceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "marketplace",
		Short: "Use your skills repo as a plugin marketplace in the Claude desktop app",
	}
	cmd.AddCommand(a.marketplaceInitCmd())
	return cmd
}

func (a *app) marketplaceInitCmd() *cobra.Command {
	var options marketplaceOptions
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write the plugin and marketplace manifests and an icon into your skills repo",
		Long: "Writes .claude-plugin/plugin.json, .claude-plugin/marketplace.json and icon.png, so the\n" +
			"Claude desktop app can add your skills repo as a plugin marketplace. The name and owner\n" +
			"come from the repo's git remote. Files that exist are skipped; --force replaces them\n" +
			"after showing the change and asking.",
		Example: "  skl marketplace init\n  skl marketplace init --dry-run\n  skl marketplace init --owner you --name my-skills",
		Args:    cobra.NoArgs,
		RunE:    func(*cobra.Command, []string) error { return a.initMarketplace(options) },
	}
	cmd.Flags().StringVar(&options.sourceAddress, "source", "", "skills repo to use, if you have several")
	cmd.Flags().StringVar(&options.name, "name", "", "plugin and marketplace name (default: the repo's name)")
	cmd.Flags().StringVar(&options.owner, "owner", "", "owner shown in the app (default: the repo's owner)")
	cmd.Flags().BoolVar(&options.force, "force", false, "replace files that already exist, after asking")
	cmd.Flags().BoolVarP(&options.yes, "yes", "y", false, "replace files without asking")
	cmd.Flags().BoolVar(&options.dryRun, "dry-run", false, "show what would be written, and change nothing")
	return cmd
}

type plannedFile struct {
	path    string
	content []byte
	action  string
}

func (a *app) initMarketplace(options marketplaceOptions) error {
	repo, err := a.marketplaceRepo(options.sourceAddress)
	if err != nil {
		return err
	}
	owner, name, err := a.marketplaceNames(repo, options)
	if err != nil {
		return err
	}
	files, err := marketplaceFiles(repo, owner, name)
	if err != nil {
		return err
	}
	var replacing []fileChange
	for i := range files {
		existing, err := readFileIfExists(files[i].path)
		switch {
		case err != nil:
			return err
		case existing == nil:
			files[i].action = actionCreated
		case string(existing) == string(files[i].content):
			files[i].action = actionUnchanged
		case options.force:
			files[i].action = "replaced"
			change := fileChange{Action: "replaced", Path: files[i].path}
			if files[i].path != filepath.Join(repo, iconFile) {
				change.Diff = diffLines(string(existing), string(files[i].content))
			}
			replacing = append(replacing, change)
		default:
			files[i].action = "skipped"
		}
	}
	if options.dryRun {
		a.printMarketplace(repo, owner, name, files, true)
		return nil
	}
	if len(replacing) > 0 {
		confirmed, err := a.confirmChanges(replacing, options.yes)
		if err != nil {
			return err
		}
		if !confirmed {
			for i := range files {
				if files[i].action == "replaced" {
					files[i].action = "skipped"
				}
			}
		}
	}
	for _, file := range files {
		if file.action != actionCreated && file.action != "replaced" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file.path, file.content, 0o644); err != nil {
			return err
		}
	}
	a.printMarketplace(repo, owner, name, files, false)
	return nil
}

// marketplaceRepo is the skills repo in the current folder, or the configured
// one, so the command works from inside a clone that skl didn't make.
func (a *app) marketplaceRepo(sourceAddress string) (string, error) {
	if sourceAddress == "" && isFolder(filepath.Join(a.cwd, "skills")) && fileio.Exists(filepath.Join(a.cwd, ".git")) {
		return a.cwd, nil
	}
	return a.skillsRepo(sourceAddress)
}

func (a *app) marketplaceNames(repo string, options marketplaceOptions) (owner, name string, err error) {
	owner, name = options.owner, options.name
	if remote, err := a.git().RemoteURL(repo); err == nil {
		if src, err := source.Parse(remote); err == nil {
			parts := strings.Split(src.ID, "/")
			if len(parts) >= 3 && !filepath.IsAbs(src.ID) {
				if owner == "" {
					owner = parts[len(parts)-2]
				}
				if name == "" {
					name = parts[len(parts)-1]
				}
			}
		}
	}
	if name == "" {
		name = filepath.Base(repo)
	}
	name = strings.Trim(notPluginName.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if name == "" {
		return "", "", errors.New("can't make a plugin name from this repo; pass --name")
	}
	if owner == "" {
		return "", "", errors.New("can't tell the owner from the repo's remote; pass --owner")
	}
	return owner, name, nil
}

func marketplaceFiles(repo, owner, name string) ([]plannedFile, error) {
	count := 0
	if built, err := index.Build(repo, target.Agents()); built != nil {
		count = len(built.Skills)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	description := fmt.Sprintf("Agent skills from %s, kept with skl", owner)
	plugin, err := fileio.EncodeJSON(pluginManifest{
		Name: name, Description: description, Version: "1.0.0", Author: manifestName{owner}, Icon: "./" + iconFile,
	})
	if err != nil {
		return nil, err
	}
	marketplace, err := fileio.EncodeJSON(marketplaceManifest{
		Name: name, Description: description, Owner: manifestName{owner},
		Plugins: []marketplacePlugin{{Name: name, Source: "./", Description: fmt.Sprintf("%s from %s", skillCount(count), owner)}},
	})
	if err != nil {
		return nil, err
	}
	icon, err := defaultIcon(name)
	if err != nil {
		return nil, err
	}
	return []plannedFile{
		{path: filepath.Join(repo, pluginFolder, pluginFile), content: plugin},
		{path: filepath.Join(repo, pluginFolder, marketplaceFile), content: marketplace},
		{path: filepath.Join(repo, iconFile), content: icon},
	}, nil
}

type marketplaceFileReport struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

func (a *app) printMarketplace(repo, owner, name string, files []plannedFile, dryRun bool) {
	reports := make([]marketplaceFileReport, len(files))
	for i, file := range files {
		reports[i] = marketplaceFileReport{Path: file.path, Action: file.action}
	}
	address := owner + "/" + filepath.Base(repo)
	if remote, err := a.git().RemoteURL(repo); err == nil {
		if src, err := source.Parse(remote); err == nil && !filepath.IsAbs(src.ID) {
			parts := strings.Split(src.ID, "/")
			address = strings.Join(parts[len(parts)-2:], "/")
		}
	}
	a.print(map[string]any{"repo": repo, "name": name, "owner": owner, "marketplace": address, "files": reports, "dry_run": dryRun}, func() {
		for _, file := range files {
			action := file.action
			if dryRun && (action == actionCreated || action == "replaced") {
				action = "would be " + action
			}
			a.printf("%-9s  %s\n", action, a.shortPath(file.path))
		}
		if dryRun {
			a.printf("Nothing was changed.\n")
			return
		}
		if slices.ContainsFunc(files, func(file plannedFile) bool { return file.action == actionCreated || file.action == "replaced" }) {
			git := "git"
			if where := a.shortPath(repo); where != "." {
				git = "git -C " + where
			}
			a.printf("\nskl push publishes only skills/ and index.json, so publish these files with git:\n")
			a.printf("  %s add %s %s\n  %s commit -m \"Add Claude plugin marketplace\"\n  %s push\n", git, pluginFolder, iconFile, git, git)
			a.printf("Then in the Claude desktop app, open Explore > Plugins > Add marketplace and enter: %s\n", address)
		}
	})
}

func skillCount(n int) string {
	if n == 1 {
		return "1 skill"
	}
	return fmt.Sprintf("%d skills", n)
}

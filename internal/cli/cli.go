package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/Priyadharshan0903/SkillLab/internal/config"
	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

var errAlreadyReported = errors.New("")

type app struct {
	out  io.Writer
	json bool
	// gainNoResults is set by a search that found nothing, for skl gain.
	gainNoResults bool
	home          string
	cwd           string
	machine       *config.Machine
}

func Run(args []string, stdout, stderr io.Writer) int {
	counted := &countingWriter{w: stdout}
	a := &app{out: counted}
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteC()
	code := 0
	switch {
	case err == nil:
	case errors.Is(err, errAlreadyReported):
		code = 1
	case a.json || slices.Contains(args, "--json"):
		a.printJSON(map[string]string{"error": err.Error()})
		code = 1
	default:
		fmt.Fprintln(stderr, "error:", err)
		code = 1
	}
	if cmd != nil {
		a.recordCommandGain(cmd, cmd.Flags().Args(), counted.n)
	}
	return code
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:               "skl",
		Short:             "Install agent skills from your own git repo, per project",
		Version:           version(),
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: func(*cobra.Command, []string) error { return a.loadEnvironment() },
	}
	root.SetVersionTemplate("skl {{.Version}}\n")
	root.PersistentFlags().BoolVar(&a.json, "json", false, "print machine-readable JSON")
	root.AddCommand(a.marketplaceCmd())
	root.AddCommand(
		a.initCmd(), a.setupCmd(), a.listCmd(), a.searchCmd(), a.catalogCmd(), a.showCmd(),
		a.addCmd(), a.removeCmd(), a.syncCmd(), a.updateCmd(), a.statusCmd(), a.agentsCmd(),
		a.newCmd(), a.importCmd(), a.indexCmd(), a.pushCmd(), a.hookCmd(), a.uninstallCmd(), a.doctorCmd(), a.gainCmd(),
	)
	return root
}

func (a *app) loadEnvironment() (err error) {
	if err := a.findFolders(); err != nil {
		return err
	}
	a.machine, err = config.LoadMachine(a.home, target.Agents())
	return err
}

func (a *app) findFolders() (err error) {
	if a.home, err = os.UserHomeDir(); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	a.cwd, err = filepath.EvalSymlinks(cwd)
	return err
}

func (a *app) print(jsonValue any, printText func()) {
	if a.json {
		a.printJSON(jsonValue)
		return
	}
	printText()
}

func (a *app) printJSON(value any) {
	data, _ := fileio.EncodeJSON(value)
	a.out.Write(data)
}

func (a *app) printf(format string, args ...any) {
	fmt.Fprintf(a.out, format, args...)
}

func (a *app) git() source.Git {
	return source.Git{NoPrompt: a.json}
}

func (a *app) sourceDir(src config.Source) string {
	return source.Dir(a.home, src)
}

func (a *app) findSource(address string) (config.Source, error) {
	wanted, err := source.Parse(address)
	if err != nil {
		return wanted, err
	}
	for _, configured := range a.machine.Sources {
		if source.SameID(configured.ID, wanted.ID) {
			return configured, nil
		}
	}
	return wanted, fmt.Errorf("skills repo %s is not set up on this machine; if you trust it, run: skl init --repo %s", wanted.ID, wanted.ID)
}

func (a *app) requireSources() error {
	if len(a.machine.Sources) == 0 {
		return errors.New("no skills repo is set up yet; run: skl init --repo <url>")
	}
	return nil
}

func (a *app) chosenOrOnlySource(address string) (config.Source, error) {
	if address != "" {
		return a.findSource(address)
	}
	if err := a.requireSources(); err != nil {
		return config.Source{}, err
	}
	if len(a.machine.Sources) > 1 {
		return config.Source{}, errors.New("you have several skills repos; choose one with --source")
	}
	return a.machine.Sources[0], nil
}

func (a *app) sourceIDs() []string {
	var ids []string
	for _, src := range a.machine.Sources {
		ids = append(ids, src.ID)
	}
	return ids
}

func (a *app) shortPath(path string) string {
	if relative, err := filepath.Rel(a.cwd, path); err == nil && !strings.HasPrefix(relative, "..") {
		return relative
	}
	if relative, err := filepath.Rel(a.home, path); err == nil && !strings.HasPrefix(relative, "..") {
		return filepath.Join("~", relative)
	}
	return path
}

func withoutControlCharacters(text string, allowed ...rune) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !slices.Contains(allowed, r) {
			return -1
		}
		return r
	}, text)
}

// Package cli implements the skl commands.
package cli

import (
	"encoding/json"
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
	"github.com/Priyadharshan0903/SkillLab/internal/source"
	"github.com/Priyadharshan0903/SkillLab/internal/target"
)

type app struct {
	out     io.Writer
	json    bool
	home    string
	cwd     string
	machine *config.Machine
	// files are the files outside the skills folders that a command wrote.
	files []fileChange
}

// errReported means the command failed but its output already says why.
var errReported = errors.New("")

// Run executes skl and returns its exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	a := &app{out: stdout}
	root := a.root()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	if err == nil {
		return 0
	}
	if !errors.Is(err, errReported) {
		// Checked in args too, because a bad flag stops parsing early.
		if a.json || slices.Contains(args, "--json") {
			a.json = true
			a.print(map[string]string{"error": err.Error()}, nil)
		} else {
			fmt.Fprintln(stderr, "error:", err)
		}
	}
	return 1
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "skl",
		Short:         "Install agent skills from your own git repo, per project",
		Version:       version(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) (err error) {
			if a.home, err = os.UserHomeDir(); err != nil {
				return err
			}
			if a.cwd, err = os.Getwd(); err != nil {
				return err
			}
			if a.cwd, err = filepath.EvalSymlinks(a.cwd); err != nil {
				return err
			}
			a.machine, err = config.LoadMachine(a.home, target.Agents())
			return err
		},
	}
	root.SetVersionTemplate("skl {{.Version}}\n")
	root.PersistentFlags().BoolVar(&a.json, "json", false, "print machine-readable JSON")
	root.AddCommand(
		a.initCmd(), a.setupCmd(), a.listCmd(), a.searchCmd(), a.catalogCmd(), a.showCmd(),
		a.addCmd(), a.removeCmd(), a.syncCmd(), a.updateCmd(), a.statusCmd(), a.agentsCmd(),
		a.newCmd(), a.importCmd(), a.indexCmd(), a.pushCmd(), a.hookCmd(),
	)
	return root
}

// print writes v as JSON, or calls text for people.
func (a *app) print(v any, text func()) {
	if !a.json {
		text()
		return
	}
	enc := json.NewEncoder(a.out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func (a *app) printf(format string, args ...any) { fmt.Fprintf(a.out, format, args...) }

func (a *app) git() source.Git { return source.Git{NoPrompt: a.json} }

func (a *app) sourceDir(s config.Source) string { return source.Dir(a.home, s) }

// findSource looks up a configured source by ID or any form of its URL.
func (a *app) findSource(ref string) (config.Source, error) {
	want, err := source.Parse(ref)
	if err != nil {
		return want, err
	}
	for _, s := range a.machine.Sources {
		if source.SameID(s.ID, want.ID) {
			return s, nil
		}
	}
	// Not cloned automatically: a project you just downloaded must not be able to
	// bring in skills from a repo you never chose.
	return want, fmt.Errorf("skills repo %s is not set up on this machine; if you trust it, run: skl init --repo %s", want.ID, want.ID)
}

func (a *app) needSources() error {
	if len(a.machine.Sources) == 0 {
		return errors.New("no skills repo is set up yet; run: skl init --repo <url>")
	}
	return nil
}

// short shows a path relative to the current folder or home when that is shorter.
func (a *app) short(path string) string {
	if rel, err := filepath.Rel(a.cwd, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	if rel, err := filepath.Rel(a.home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return path
}

// plain drops control characters, so text from a skills repo can't send escape
// codes to the terminal.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

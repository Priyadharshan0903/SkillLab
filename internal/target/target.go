// Package target installs skills into the folders each agent reads.
package target

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed targets.json
var targetsJSON []byte

// targets maps each agent to its skills folders: "project" is relative to the
// project root, "global" to the home folder.
var targets = func() map[string]struct{ Project, Global string } {
	var t map[string]struct{ Project, Global string }
	if err := json.Unmarshal(targetsJSON, &t); err != nil {
		panic("targets.json: " + err.Error())
	}
	return t
}()

const claudeDirEnv = "CLAUDE_CONFIG_DIR"

// ClaudeDir is where Claude Code keeps its settings, CLAUDE.md and global skills:
// $CLAUDE_CONFIG_DIR when it is set, as it is for a second Claude account, else
// .claude under home.
func ClaudeDir(home string) string {
	dir := os.Getenv(claudeDirEnv)
	switch {
	case dir == "":
		return filepath.Join(home, ".claude")
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		return filepath.Join(home, dir[1:])
	}
	return filepath.Clean(dir)
}

// Agents lists every agent skl can install into.
func Agents() []string { return slices.Sorted(maps.Keys(targets)) }

// Path is where an agent reads skills: under the project root, or under the home
// folder for global skills.
func Path(root string, global bool, agent string) string {
	if global && agent == "claude-code" && os.Getenv(claudeDirEnv) != "" {
		return filepath.Join(ClaudeDir(root), "skills")
	}
	rel := targets[agent].Project
	if global {
		rel = targets[agent].Global
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// Folder is one skills folder on disk and the agents that read it.
type Folder struct {
	Path   string
	Agents []string
	// Want holds the skills that belong here, by name.
	Want map[string]Wanted
}

// Wanted is a skill to install.
type Wanted struct {
	Dir    string   // folder in the source clone
	Source string   // source ID
	Agents []string // agents it supports; empty means all
}

// Folders returns every agent folder under root with the skills each should
// hold. Agents that aren't enabled want nothing, so sync cleans up after an
// agent is removed. Agents that read the same folder share one entry.
func Folders(root string, global bool, enabled []string, skills map[string]Wanted) ([]*Folder, error) {
	for _, a := range enabled {
		if _, ok := targets[a]; !ok {
			return nil, fmt.Errorf("unknown agent %q (known: %s); if a newer skl supports it, run: brew upgrade skl", a, strings.Join(Agents(), ", "))
		}
	}
	byPath := map[string]*Folder{}
	var out []*Folder
	for _, agent := range Agents() {
		path := realPath(Path(root, global, agent))
		f := byPath[path]
		if f == nil {
			f = &Folder{Path: path, Want: map[string]Wanted{}}
			byPath[path] = f
			out = append(out, f)
		}
		f.Agents = append(f.Agents, agent)
		if !slices.Contains(enabled, agent) {
			continue
		}
		for name, w := range skills {
			if len(w.Agents) == 0 || slices.Contains(w.Agents, agent) {
				f.Want[name] = w
			}
		}
	}
	return out, nil
}

// realPath resolves symlinks in the part of path that exists.
func realPath(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	if _, err := os.Lstat(path); err == nil || filepath.Dir(path) == path {
		return path
	}
	return filepath.Join(realPath(filepath.Dir(path)), filepath.Base(path))
}

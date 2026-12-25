package target

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Priyadharshan0903/SkillLab/internal/fileio"
)

const (
	ClaudeCode = "claude-code"
	Codex      = "codex"
	Cursor     = "cursor"
	Qwen       = "qwen"
	Droid      = "droid"
	Kimi       = "kimi"
	// Antigravity is opt-in: its global skills need a folder of their own.
	Antigravity = "antigravity"
)

var skillsFolders = map[string]string{
	ClaudeCode:  ".claude/skills",
	Codex:       ".agents/skills",
	Cursor:      ".agents/skills",
	Qwen:        ".agents/skills",
	Droid:       ".agents/skills",
	Kimi:        ".agents/skills",
	Antigravity: ".agents/skills",
}

// optInAgents are known agents that a new machine doesn't turn on by itself.
var optInAgents = []string{Antigravity}

type WantedSkill struct {
	Dir    string
	Source string
	Agents []string
}

func (w WantedSkill) Supports(agent string) bool {
	return len(w.Agents) == 0 || slices.Contains(w.Agents, agent)
}

type Folder struct {
	Path   string
	Agents []string
	Wanted map[string]WantedSkill
}

func Agents() []string {
	return slices.Sorted(maps.Keys(skillsFolders))
}

// DefaultAgents are the agents a new machine turns on: every known agent
// except the opt-in ones.
func DefaultAgents() []string {
	return slices.DeleteFunc(Agents(), func(agent string) bool { return slices.Contains(optInAgents, agent) })
}

func ClaudeDir(home string) string {
	return configDir(home, "CLAUDE_CONFIG_DIR", ".claude")
}

func CodexDir(home string) string {
	return configDir(home, "CODEX_HOME", ".codex")
}

// QwenDir is Qwen Code's own folder, which holds its settings.json.
func QwenDir(home string) string {
	return configDir(home, "QWEN_HOME", ".qwen")
}

// AntigravityConfigDir is ~/.gemini/config, which the Antigravity app, CLI and
// IDE all read for global skills and hooks.
func AntigravityConfigDir(home string) string {
	return filepath.Join(home, ".gemini", "config")
}

// KimiDir is Kimi Code CLI's own folder, which holds its config.toml.
func KimiDir(home string) string {
	return configDir(home, "KIMI_CODE_HOME", ".kimi-code")
}

func configDir(home, variable, defaultName string) string {
	dir := os.Getenv(variable)
	switch {
	case dir == "":
		return filepath.Join(home, defaultName)
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		return filepath.Join(home, dir[1:])
	}
	return filepath.Clean(dir)
}

func SkillsPath(root string, global bool, agent string) string {
	if global && agent == ClaudeCode {
		return filepath.Join(ClaudeDir(root), "skills")
	}
	if global && agent == Antigravity {
		return filepath.Join(AntigravityConfigDir(root), "skills")
	}
	return filepath.Join(root, filepath.FromSlash(skillsFolders[agent]))
}

func Folders(root string, global bool, enabledAgents []string, skills map[string]WantedSkill) ([]*Folder, error) {
	for _, agent := range enabledAgents {
		if _, known := skillsFolders[agent]; !known {
			return nil, fmt.Errorf("unknown agent %q (known: %s); if a newer skl supports it, run: brew upgrade skl", agent, strings.Join(Agents(), ", "))
		}
	}
	folderByPath := map[string]*Folder{}
	var folders []*Folder
	// Opt-in agents come last, so turning one on doesn't reorder the folders
	// of the agents before it.
	for _, agent := range append(DefaultAgents(), optInAgents...) {
		path := resolveExistingLinks(SkillsPath(root, global, agent))
		folder := folderByPath[path]
		if folder == nil {
			folder = &Folder{Path: path, Wanted: map[string]WantedSkill{}}
			folderByPath[path] = folder
			folders = append(folders, folder)
		}
		folder.Agents = append(folder.Agents, agent)
		if !slices.Contains(enabledAgents, agent) {
			continue
		}
		for name, wanted := range skills {
			if wanted.Supports(agent) {
				folder.Wanted[name] = wanted
			}
		}
	}
	return folders, nil
}

func resolveExistingLinks(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if fileio.Exists(path) || parent == path {
		return path
	}
	return filepath.Join(resolveExistingLinks(parent), filepath.Base(path))
}

// Package examples holds the files that ship with skl.
package examples

import _ "embed"

// SkillLab is the SKILL.md that tells agents how to use skl.
//
//go:embed skilllab/SKILL.md
var SkillLab []byte

// ClaudeBlock is the note that skl keeps between its markers in CLAUDE.md.
//
//go:embed agent/claude-block.md
var ClaudeBlock []byte

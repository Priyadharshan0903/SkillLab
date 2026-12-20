package examples

import _ "embed"

//go:embed skilllab/SKILL.md
var LibrarySkill []byte

//go:embed agent/claude-note.md
var ClaudeNote []byte

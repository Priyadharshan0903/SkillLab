// Package examples holds the skills that ship with skl.
package examples

import _ "embed"

// SkillLab is the SKILL.md that tells agents how to use skl.
//
//go:embed skilllab/SKILL.md
var SkillLab []byte

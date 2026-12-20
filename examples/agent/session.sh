#!/bin/sh
# Managed by skl: 'skl setup --hook' rewrites this file, so edits here are lost.
# SessionStart hook for Claude Code: tells the agent that skl exists, and warns
# when the skilllab skill is not installed where this agent looks for skills.
# Silent when skl is not installed. Needs no jq or python.

command -v skl >/dev/null 2>&1 || exit 0

cfg="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"

msg="skl is installed. The user keeps their agent skills in their own git repo and skl installs them per project. When a task needs a skill that no loaded skill covers, run 'skl search <words> --json', then 'skl add <name> --json' inside the project, and tell the user what you added. Read any script a skill lists before running it. Do not run 'skl push', 'skl init' or any --force flag unless the user asks."

if [ ! -f "$cfg/skills/skilllab/SKILL.md" ]; then
  msg="$msg NOTE: the skilllab skill is not installed in $cfg/skills, so this agent cannot see skl's own instructions. Suggest the user run 'skl setup', then check that $cfg/skills/skilllab exists."
fi

printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$msg"

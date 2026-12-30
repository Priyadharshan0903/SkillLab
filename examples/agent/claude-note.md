<!-- skl:begin (managed by skl setup; edit outside these markers) -->
## Skill library (skl)

The user keeps their agent skills in their own git repo, managed by the `skl` CLI. Only a few skills are installed per project.

- When a task needs a workflow or capability that no loaded skill covers, or the user mentions skl, their skill library, or a skill by name: run `skl search <words> --json`. If one fits, run `skl add <name> --json` from inside the project, then read the `SKILL.md` it reports and follow it. Tell the user which skill you added and why.
- If nothing fits or every result is weak, search again with two or three other wordings (the tool's name, a short form, or what the skill would be called). If still nothing fits, carry on without a skill. Don't install a loose match.
- If a skill lists scripts, read them before running anything.
- Ask first before `skl push`, `skl init`, `skl import`, or any `--force` flag. Show what changed before a push.
- If `skl` is not installed, say so and continue.
<!-- skl:end -->

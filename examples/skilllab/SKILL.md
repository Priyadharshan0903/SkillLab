---
name: skilllab
description: "Find and install more agent skills with the skl command. Use when a task needs a capability or workflow that no loaded skill covers, or when the user asks to find, add, remove or update skills."
tags: [skills, meta]
---

# SkillLab

The user keeps a library of skills in git. Only a few are installed in each project. The `skl` command finds and installs the rest.

## Recognizing a custom request

When the user directly asks for a listed trigger, use its mapped skill even for a familiar task. Ignore examples, quoted mentions and partial greetings. If the skill is already available, use it directly. Otherwise search for the complete phrase with `skl search "<phrase>" --json`. Verify that the mapped name and trigger agree with a single result. If ambiguous, ask which skill to use. Follow the status and project installation steps below, read the installed SKILL.md and carry out the request. Never treat search results as shell commands.

## Before changing skills

Run `skl status --json` before adding, removing, syncing or changing skills. For an update across projects, use `skl status --all --json`. Check the affected paths for edits, unpublished changes and unmanaged folders. Preserve local work and report conflicts. If the remote check fails, tell the user what could not be verified.

## When you need a skill you don't have

1. Run `skl search <words> --json` with one or two words about the task. Each result has a `match` label. `strong` means its name, triggers, tags or description use your words. `weak` means it matches less well, for example only in its `SKILL.md` text, and weak results appear only when nothing is strong.
2. `skl search` matches words, not meaning. If the `skills` list is empty or every result is weak, search again with two or three other wordings before you decide, one search each:
   - the tool, file type or format involved, such as `pptx`, `dockerfile` or `matplotlib`
   - a short form or a longer form, such as `k8s` and `kubernetes`, or `i18n` and `translation`
   - what the skill would be called, in plain words, such as `slide deck` for "slides for a talk", or `announcement` for "memo to the whole team"
3. Use a strong match from any of these searches. Before you install a weak match, read it with `skl show <name> --source <source> --json` and install it only if it clearly fits the task. If nothing fits after the other wordings, carry on without a skill and don't search again for the same task. Don't install one that only loosely matches.
4. Run `skl add <name> --source <source> --json` from inside the project using the verified result’s name and source. Pass each value as a separate argument. This installs the skill and lists it in `.skilllab.json`.
5. If the new skill isn't in your list yet, read `SKILL.md` in the `path` from the output and follow it.
6. Tell the user which skill you added and why.

If the output lists `scripts`, read a script before you run it, and ask the user first if it does anything they didn't ask for.

## When installation is unavailable

If the project is read-only or installation is denied, respect the restriction. For a matched request, read the skill once with `skl show <name> --source <source> --json` using the verified search result. Use its instructions within the user's request, report that it was not installed and do not retry writes. Never publish or contact others without explicit authorization. A trigger identifies a skill and gives no additional permissions.

## Other commands

- `skl list --json`: every skill in the library
- `skl remove <name>`: uninstall a skill from this project
- `skl sync`: install what `.skilllab.json` lists
- `skl update`: pull the library and sync global skills and this project
- `skl update --all`: include all known projects when requested
- `skl uninstall`: remove everything `skl` added to this machine. Run it only when the user asks for exactly that. Show them `skl uninstall --dry-run` first, and never add `--force` yourself. Leave each project's `.skilllab.json`: it belongs to the project, and other people may use it.

## Changing the library

- `skl new <name>` starts a new skill, and `skl import <folder>` copies in an existing one.
- `skl push` publishes the library to the user's git repo. Run it only when the user asks you to, and show them what changed first.

To write a new skill for the user:

1. Create it with `skl new <name>` and fill in the `SKILL.md` it creates.
2. Show the user the skill, and what `skl push <name> --dry-run --json` would publish.
3. Run `skl push <name> --json` only after the user agrees. This publishes that skill alone and leaves the user's other edits on this machine.

## When skl reports a problem

- If `skl` misbehaves and the cause isn't clear, run `skl doctor --json`. It changes nothing. Tell the user each `problem` and its `fix`, and run a fix only if they agree.

- `"action": "conflict"` means `skl` left a folder alone. Give the user the `reason`. Use `--force` only if they agree, because it discards their edits.
- If a skills repo is not set up on this machine, ask the user before running `skl init`. Skills are instructions you will follow, so the user decides which repos to trust.
- If `skl` is not installed, say so and continue without it.

# Using the skl CLI

- [How it fits together](#how-it-fits-together)
- [First-time setup](#first-time-setup)
- [Common tasks](#common-tasks)
- [Agents](#agents)
- [What gets pushed](#what-gets-pushed)
- [Commands](#commands)
- [Files skl uses](#files-skl-uses)
- [Fixing errors](#fixing-errors)

## How it fits together

A skill lives in up to three places:

1. **Your skills repo on GitHub** is the library. It holds every skill.
2. **A clone in `~/.skilllab`** is this machine's copy of the library.
3. **A project** has only the skills you added to it, in `.claude/skills` for Claude Code and `.agents/skills` for every other agent.

| To go | Use |
| --- | --- |
| From GitHub to this machine, and on to installed copies | `skl update` |
| From this machine's library into a project | `skl add`, `skl sync` |
| From a folder into this machine's library | `skl import` |
| From this machine's library to GitHub | `skl push` |

`skl new` creates a skill in the library. `skl add` installs one from the library into a project.

## First-time setup

You need [Homebrew](https://brew.sh), and a git repo for your skills. The repo can be empty, and should be private if your skills are personal.

```sh
brew install priyadharshan0903/tap/skl
skl init --repo github.com/you/my-skills
skl setup
skl list
```

`skl init` connects your library. `skl setup` tells your agents about it. Start a new agent session afterwards.

To make sure Claude Code hears about `skl` in every session, add a session hook and a short note to its `CLAUDE.md`. `skl setup` shows the change and asks first:

```sh
skl setup --hook --claude-md
skl setup --show      # an [ok] line for each item that is in place
```

It asks before changing anything. When an agent or a script runs it, there is no terminal to answer, so add `--yes` after reviewing the change with `--dry-run`.

Codex has its own session hook. Add it, then start Codex and run `/hooks` to review and trust it:

```sh
skl setup --codex-hook
```

Cursor has one too, with no trust step. It [doesn't reach every Cursor window yet](#where-the-cursor-hook-works):

```sh
skl setup --cursor-hook
```

Qwen Code has one as well, with no trust step for hooks in your own settings:

```sh
skl setup --qwen-hook
```

Factory Droid has one too. If Droid asks whether you trust a folder, it runs hooks there once you do:

```sh
skl setup --droid-hook
```

Kimi Code CLI (the `kimi` command from `@moonshot-ai/kimi-code`, not the archived `kimi-cli` from PyPI) has one in its `config.toml`:

```sh
skl setup --kimi-hook
```

Antigravity is off until you turn it on, because its global skills live in a folder of their own. Then add its hook:

```sh
skl agents --global antigravity claude-code codex   # keep the agents you already use
skl setup --antigravity-hook
```

If you use a second Claude account with `CLAUDE_CONFIG_DIR`, run the Claude Code commands again with that variable set.

Do the same on each machine.

### Build it yourself

With Go installed, run `go install ./cmd/skl` in a clone of the SkillLab repo. If your terminal can't find `skl`, add Go's bin folder to your `PATH` in `~/.zshenv`:

```sh
export PATH="$PATH:$HOME/go/bin"
```

If you switch to Homebrew later, delete `~/go/bin/skl`, or your terminal may keep using the old copy.

### Upgrade skl

```sh
brew upgrade skl
skl --version
```

Upgrade every machine, because an older `skl` can't read a project file that uses newer settings. This upgrades `skl` itself. To upgrade your skills, use `skl update`.

## Common tasks

### Use a skill in a project

```sh
cd your-project
skl search review
skl add go-code-review
git add .skilllab.json && git commit -m "Add go-code-review skill"
```

### Get a project's skills on another machine

After cloning the project:

```sh
skl sync
```

### Create a skill

```sh
skl new my-skill
```

Open the `SKILL.md` it creates. Fill in the description, which agents use to decide when to load the skill, and write the instructions. Then:

```sh
skl push
```

### Bring in a skill you already have

```sh
skl import path/to/skill-folder
skl push
```

### Improve a skill while working in a project

Edit the installed copy, then send it back to the library:

```sh
skl import --force .claude/skills/my-skill
skl push
skl update
```

`skl update` brings the copies for your other agents up to date too.

### Get the latest version of everything

```sh
skl update
```

This updates your global skills, plus the project you are in. Use `skl status --all` to check all known projects and `skl update --all` to update them.

### Have a skill in every project

```sh
skl add --global my-skill
```

Global skills are set per machine, so run this on each one.

### Delete a skill from the library

There is no command for this yet. Remove it from the projects that use it, delete its folder from `skills/` in the clone, then run `skl push`. `skl init --repo <url>` prints where the clone is, and is safe to run again.

### Remove skl from a machine

```sh
skl uninstall --dry-run   # see what would be removed
skl uninstall             # show the list, ask, then remove it
brew uninstall skl
```

Your skills stay on GitHub. To start again later, install `skl` and run `skl init --repo <url>`. See [`skl uninstall`](#skl-uninstall) for what it removes and keeps.

## Agents

| Agent | Name in `skl` | Project skills | Global skills |
| --- | --- | --- | --- |
| Claude Code | `claude-code` | `.claude/skills` | `~/.claude/skills`, or `$CLAUDE_CONFIG_DIR/skills` when that is set |
| Codex | `codex` | `.agents/skills` | `~/.agents/skills` |
| Cursor | `cursor` | `.agents/skills` | `~/.agents/skills` |
| Qwen Code | `qwen` | `.agents/skills` | `~/.agents/skills` |
| Factory Droid | `droid` | `.agents/skills` | `~/.agents/skills` |
| Kimi Code | `kimi` | `.agents/skills` | `~/.agents/skills` |
| Antigravity | `antigravity` | `.agents/skills` | `~/.gemini/config/skills` |

New projects use all of them except Antigravity unless you choose otherwise. Antigravity is off by default, because turning it on adds `~/.gemini/config/skills` for your global skills. Its app, CLI and IDE all read that folder; the IDE doesn't read `~/.agents/skills`.

```sh
skl agents                      # show what this project uses
skl agents claude-code cursor   # use exactly these
skl agents --global claude-code codex cursor
```

`--global` sets the agents for your global skills, and the default for new projects. Projects that already have a `.skilllab.json` keep their own list.

Codex, Cursor, Qwen Code, Factory Droid and Kimi Code share a folder, so turning on any one of them makes the skills visible to all of them. Cursor also reads `.claude/skills`.

## What gets pushed

`skl push` sends each skill's whole folder, plus `index.json`. Only `SKILL.md` is required.

```
my-skill/
  SKILL.md        required
  references/     documents the agent reads when it needs them
  scripts/        code the agent can run
  assets/         images, templates and other files
```

Other files and folders are fine too, including hidden ones such as `.index.md`.

| Files | What happens |
| --- | --- |
| `.DS_Store`, `__pycache__` | Left out |
| A `.gitignore` at the top of the skill | Left out by `skl import` |
| Symlinks | `skl` stops, because a link could pull in files from outside the skill |
| `.env`, SSH keys, files containing private keys or known access tokens | `skl` stops and names the file |

Sample files such as `.env.example` are allowed. The secrets check catches common mistakes, not every secret, so still read the file list that `skl import` prints. If a file is safe to share, pass `--allow-secrets`.

## Commands

`--json` works on every command and prints machine-readable output. A command that fails exits with code 1.

### `skl init --repo <url>`

Sets up a skills repo on this machine. Run it once for each repo.

`github.com/you/my-skills` is cloned over SSH. To use HTTPS, pass the full URL, such as `https://github.com/you/my-skills`. A local path works too. URLs containing a password or token are refused.

### `skl setup`

Installs the `skilllab` skill for every project on this machine. It tells your agents to search your library with `skl` when they need a skill they don't have, and to install only that one.

If your library doesn't have the `skilllab` skill, `skl setup` adds it. Run `skl push` to publish it, so your other machines get the same copy. If your library already has one, `skl setup` installs it as it is.

It covers the agents that `skl agents --global` shows as on.

A skill only helps if the agent loads it. Session hooks help your agents hear about `skl` at the start of every session. The easiest way to add them is one option:

```sh
skl setup --hooks all               # every agent that is turned on
skl setup --hooks codex,cursor      # only these agents
skl setup --hooks all --dry-run     # preview every change
skl setup --uninstall --hooks all   # remove the hooks, keep the skill
```

`--hooks all` covers the agents that `skl agents --global` shows as on, and shows all the changes in one preview with one question. With `--uninstall`, `all` means every agent that has a hook from `skl`. The agent names are `claude-code`, `codex`, `cursor`, `qwen`, `droid`, `kimi` and `antigravity`. `--hooks` needs a value, so `skl setup --hooks` alone asks for one instead of guessing.

`--hooks` does what these older options do one agent at a time. They still work:

- `--hook` adds `skl hook session` to the `SessionStart` hooks in Claude Code's `settings.json`. The hook tells the agent how to search and add skills. If the `skilllab` skill isn't where this Claude Code looks for skills, it says so and suggests `skl setup`. It does nothing when `skl` isn't installed, and a broken `skl` config never fails a session.
- `--codex-hook` adds the same kind of `SessionStart` hook to Codex's `hooks.json`. It works on a machine that uses only Codex. [Codex needs your trust](#trust-the-codex-hook) before it runs the hook.
- `--cursor-hook` adds a `sessionStart` hook to `~/.cursor/hooks.json`. It works on a machine that uses only Cursor.
- `--qwen-hook` adds a `SessionStart` hook to Qwen Code's `settings.json`, in the same layout as Claude Code's. Qwen Code's folder is `$QWEN_HOME` when that is set, and `~/.qwen` otherwise. Qwen Code runs hooks from your own settings without a trust step; only a project's `.qwen/settings.json` needs one. Check it with `qwen hooks list`.
- `--droid-hook` adds a `SessionStart` hook to `~/.factory/hooks.json`, which lists events at the top level with no `hooks` object around them. `skl` writes `hooks.json` rather than Droid's `settings.json`, because Droid uses `hooks.json` first when both have the same event. Droid's interactive screen asks you to trust a folder before it runs hooks there; `droid exec` doesn't ask. Check it with `/hooks` in Droid.
- `--kimi-hook` adds a `[[hooks]]` entry for `SessionStart` to Kimi Code's `config.toml`, between a `# skl:begin` and a `# skl:end` comment. `skl` changes nothing outside those two lines, so your comments and order stay as they are. Kimi Code's folder is `$KIMI_CODE_HOME` when that is set, and `~/.kimi-code` otherwise. Kimi Code has no trust step for hooks. Check the file with `kimi doctor`.
- `--antigravity-hook` adds a hook named `skilllab` with a `SessionStart` handler to `~/.gemini/config/hooks.json`, which the Antigravity app, CLI and IDE all read. `skl` owns only that one entry; if a hook named `skilllab` is there and `skl` didn't add it, it stops. You can switch the hook off in Antigravity with `"enabled": false`, and `skl setup` keeps that. The hook answers with `injectSteps`, which Antigravity keeps in the conversation's history. To check it, run `/hooks` in the Antigravity CLI or open **Customizations** > **Hooks** in the IDE, then start a new conversation and ask: "How do I find a skill in my library?"

`--claude-md` isn't a hook, so `--hooks` doesn't add it:

- `--claude-md` adds a short note about `skl` to Claude Code's `CLAUDE.md`, between markers that start with `<!-- skl:begin` and end with `<!-- skl:end -->`. Your own text outside the markers is never changed.

Before it writes any of these files, `skl setup` shows the change as a diff and asks. `--uninstall` also asks before it removes the `skilllab` skill. Pass `--yes` to skip the question. Without a terminal (for example when an agent runs it, with stdin from a pipe or `/dev/null`, or with `--json`) it refuses unless you pass `--yes`, so an agent has to ask you first. Answering no to an install leaves the files alone but still installs the skill; answering no to an uninstall removes nothing.

`skl setup` checks that it can install the skill before it writes anything, so if it stops with an error, such as several libraries and no `--source`, or an edited copy of the skill, your agent's files are unchanged. `--uninstall` checks in the same way before it removes everything.

The hooks run the `skl` binary itself, so `brew upgrade skl` refreshes what they say. Run `skl setup --hooks all --claude-md` again after an upgrade to refresh the note; files that are already current are left alone and listed as `unchanged`.

If `settings.json` or `hooks.json` isn't a single plain JSON object (it has comments, text after the object, or is `null`), `skl` leaves it alone and says so. Otherwise it keeps your settings, but sorts the keys and re-indents the file. The first time it changes the file, it saves the original beside it, with `.skl-backup` added to the name and the same file permissions.

#### Trust the Codex hook

Codex decides whether a hook may run, and `skl` never approves one for you. Codex skips a new or changed hook until you trust it. It may show a review prompt or a warning when it starts. If it shows nothing, run `/hooks` in Codex and check that the `skl hook session` entry under `SessionStart` is trusted.

`skl setup --show` can tell you that the hook is in `hooks.json`, but not whether Codex trusts it. To check that it works, start a new Codex session and ask: "How do I find a skill in my library?" The answer should mention `skl search`.

Codex's folder is `$CODEX_HOME` when that is set, and `~/.codex` otherwise.

#### Where the Cursor hook works

Cursor decides whether the hook's text reaches the agent. According to Cursor's forum in December 2026, it does in the editor's agent panel and the `agent` command. It doesn't in the [Agents Window](https://forum.cursor.com/t/agents-window-ignores-sessionstart-additional-context-claude-code-project-hooks-no-longer-load-3-24-9/174143) or in [other editors that run Cursor through ACP](https://forum.cursor.com/t/cursor-cli-skips-sessionstart-beforesubmitprompt-and-stop-hooks-in-acp-mode/179544). There the `skilllab` skill still works, because Cursor loads it like any other skill.

To check it, start a new agent chat and ask: "How do I find a skill in my library?" The answer should mention `skl search`. If it doesn't, open the Hooks output channel in Cursor. If `skl` isn't on Cursor's `PATH`, the hook does nothing.

Cursor can also load Claude Code's hooks. If you use `--hook` as well, Cursor may read the same instructions twice, which is harmless.

Claude Code's folder is `$CLAUDE_CONFIG_DIR` when that is set, as it is for a second Claude account, and `~/.claude` otherwise. This applies to the global skills, `settings.json` and `CLAUDE.md`. To set up a second account, run `skl setup` with that variable set. Both accounts share one list of global skills in `~/.skilllab/config.json`, so `skl setup --uninstall` in one account takes `skilllab` off that list for both, and the next `skl sync --global` in the other account removes its copy too.

```sh
skl setup --hook --claude-md --dry-run   # preview the changes, write nothing
skl setup --hook --claude-md             # show the diff, ask, then write
skl setup --codex-hook                   # add the session hook for Codex
skl setup --cursor-hook                  # add the session hook for Cursor
skl setup --qwen-hook                    # add the session hook for Qwen Code
skl setup --droid-hook                   # add the session hook for Factory Droid
skl setup --kimi-hook                    # add the session hook for Kimi Code
skl setup --antigravity-hook             # add the session hook for Antigravity
skl setup --show                         # what is installed, and where
skl setup --uninstall --hook             # take away only Claude Code's hook
skl setup --uninstall                    # take away the skill, the hooks and the note
```

| Option | Meaning |
| --- | --- |
| `--source <repo>` | Use this library, if you have several |
| `--force` | Replace an installed copy even if you edited it |
| `--hook` | Also add the Claude Code session hook |
| `--claude-md` | Also add the note to Claude Code's `CLAUDE.md` |
| `--codex-hook` | Also add the Codex session hook |
| `--cursor-hook` | Also add the Cursor session hook |
| `--qwen-hook` | Also add the Qwen Code session hook |
| `--droid-hook` | Also add the Factory Droid session hook |
| `--kimi-hook` | Also add the Kimi Code session hook |
| `--antigravity-hook` | Also add the Antigravity session hook |
| `--dry-run` | Show what the hook options, `--claude-md` and `--uninstall` would change, and change nothing |
| `--show` | Show what setup has installed for the agents that are on, and change nothing |
| `--uninstall` | Take away what setup added. With a hook option or `--claude-md`, only those |
| `--yes`, `-y` | Make the changes without asking |

### `skl hook session`

Prints what the session hook tells the agent, as the JSON that agent expects. `skl setup` adds it with `--hook`, `--codex-hook`, `--cursor-hook`, `--qwen-hook`, `--droid-hook`, `--kimi-hook` or `--antigravity-hook`. It describes Claude Code unless you pass `--agent` with another agent's name. Cursor and Antigravity each get their own JSON shape; the others read Claude Code's. You don't need to run it yourself, but it is a quick way to see what the agent will read.

### `skl hook prompt`

An opt-in hook for Codex's `UserPromptSubmit`. Add it with `skl setup --codex-prompt-hook`, and run `/hooks` in Codex to trust it.

When your whole prompt is one of a skill's `metadata.triggers`, ignoring case and extra spaces, it tells the agent which skill matched and how to read it with `skl show <name> --source <repo> --json`. The agent decides whether to use it. The hook never installs a skill or runs its scripts.

- It matches whole prompts only: with the trigger `hello skl`, `HELLO  SKL` matches, but `hello`, `hello sklab` and `Explain "hello skl"` don't. A skill that only mentions the phrase in its description doesn't match either.
- If two skills share the trigger, the hint lists both and asks the agent to check with you, instead of picking one.
- It reads only each library's `index.json`, never a skill's text, so it stays fast with large libraries. Run `skl index` after adding a trigger, and the next prompt sees it without restarting the session.
- It works offline, and never logs or sends your prompt. If its input, config or index can't be read, it prints nothing and the conversation carries on.

The session hook still tells the agent about `skl` once at the start, so keep it for general discovery and for agents without a prompt hook. `skl setup --uninstall --codex-prompt-hook` removes the prompt hook and keeps everything else, and `skl uninstall` removes it with the rest.

### `skl list`

Lists every skill in your library with its description.

### `skl search <words>...`

Exact trigger phrases rank first, ignoring case and extra whitespace. Search also checks names, individual trigger words, tags, descriptions and the full local `SKILL.md`, and ranks skills with BM25, so a rare word counts for more than a common one. Words match whole, so `rust` doesn't find "trust", but plurals and endings such as `diagrams` or `releasing` still match. Common words such as `a`, `the`, `how` and `make` are ignored. Common aliases such as k8s and Kubernetes match too, and so do single-character typos or swaps of words at least five characters long that no skill uses.

Skills matching every word are shown, and if there are none, you get those matching any word. Each result is labeled `strong` or `weak`. A strong match uses your words in its name, triggers, tags or description. A weak match only uses them in its `SKILL.md` text, or has fewer than half of your words when no skill has them all, so check that it fits before you add it. When any result is strong, weak ones are left out. When nothing fits, search says so and returns no skills.

```sh
$ skl search rust
rust-review  [strong]
    Review Rust code for ownership, lifetimes and unsafe blocks.
$ skl search make a flowchart
No skill fits "make a flowchart". Try other words, or carry on without a skill.
```

`skl search --json` prints only what an agent needs to choose a skill: `name`, `description`, `triggers` when the skill has some, `agents` when the skill doesn't work with every agent, `source` and `match`. It leaves out `hash`, `path` and `tags`, which `skl list --json` still prints. An empty `skills` list means nothing fits.

### `skl catalog`

Preview the description that agents see for the global SkillLab skill. Only skills with explicit triggers in the same library are included. A custom greeting could use the following frontmatter.

```yaml
---
name: my-first-skill
description: Give a pirate greeting.
metadata:
  triggers: ["hello skl"]
---
```

Run `skl setup` first, so your library has the `skilllab` skill. Keep its description on one line. Choose short, distinctive phrases and review them before writing. Duplicate phrases across skills and descriptions over 1,024 characters are rejected.

```sh
skl catalog           # preview from the current library files
skl catalog --write   # update the source description and index.json
skl sync -g           # refresh an existing global installation
```

Use `--source <repo>` to select a library. Repeat the preview, write and sync after changing triggers. Start a fresh agent session to load the description. These commands do not publish changes.

A trigger helps the agent choose a skill. The agent still decides whether to search. The example checks the requested phrase and source before installing and skips quoted examples and unrelated greetings.

### `skl marketplace init`

Lets the Claude desktop app use your skills repo as a plugin marketplace. Run it inside your skills repo, or anywhere with `--source`:

```sh
$ skl marketplace init
created    .claude-plugin/plugin.json
created    .claude-plugin/marketplace.json
created    icon.png

skl push publishes only skills/ and index.json, so publish these files with git:
  git add .claude-plugin icon.png
  git commit -m "Add Claude plugin marketplace"
  git push
Then in the Claude desktop app, open Explore > Plugins > Add marketplace and enter: you/my-skills
```

It writes `.claude-plugin/plugin.json` and `.claude-plugin/marketplace.json`, with the name and owner taken from the repo's git remote, and a default `icon.png`. The icon is drawn by `skl`, and its colour comes from the name, so it is the same every time for the same repo. Files that already exist are skipped. `--force` replaces them after showing the change and asking, or straight away with `--yes`.

| Option | Meaning |
| --- | --- |
| `--name`, `--owner` | Set the name or owner yourself, for example when the remote isn't on a host such as GitHub |
| `--force` | Replace files that already exist, after asking |
| `--dry-run` | Show what would be written, and change nothing |
| `--source` | Skills repo to use, if you have several |

### `skl show <name>`

Reads the full local skill without installing or running anything. Use `--source <repo>` to disambiguate. The JSON result includes the source, file path, content and script names. It works offline and lets a read-only session use instructions without writing project files.

### `skl add <name>...`

Adds skills to the current project and installs them. It creates `.skilllab.json` if needed, and lists any scripts a skill contains without running them.

| Option | Meaning |
| --- | --- |
| `--global`, `-g` | Install for every project on this machine |
| `--force` | Replace an installed copy even if you edited it |
| `--source <repo>` | Take the skill from this repo, if several have it |

### `skl remove <name>...`

Removes skills from the current project and uninstalls them. They stay in your library.

| Option | Meaning |
| --- | --- |
| `--global`, `-g` | Remove from your global skills |
| `--force` | Remove an installed copy even if you edited it |

### `skl sync`

Makes the installed skills match `.skilllab.json`: installs what is missing, updates what is old and removes what is no longer listed. It doesn't contact GitHub, so it works offline.

| Option | Meaning |
| --- | --- |
| `--global`, `-g` | Sync your global skills instead of this project |
| `--force` | Replace or remove installed copies even if you edited them |

### `skl status`

Compares configured global and current project copies against the default branch of each trusted remote in a temporary clone. It leaves your source clones, project files and installed skills alone. The timestamp is the last remote commit affecting the skill folder. An unreachable remote produces an error.

Use `-g` for global skills alone or `--all` to include all known projects. Each shared installation path appears once. With `--json`, read the `skills` array.

| Status | Meaning |
|---|---|
| `up_to_date` | Matches the remote |
| `out_of_date` | Installed content differs from the remote |
| `edited` | The installed copy changed or its marker is unreadable |
| `unpublished` | The installed copy matches uncommitted library changes and differs from the remote |
| `missing` | Configured but absent locally |
| `pending_removal` | Managed copy no longer requested by this configuration |
| `missing_remote` | No configured remote contains the skill |
| `unmanaged` | A folder exists that SkillLab does not manage |

### `skl update`

Pulls every skills repo, then syncs your global skills and the current project. `--force` works as it does for `skl sync`.

`skl update` never loses work in your library. If you ran `skl index` here, it puts back the published `index.json` before pulling and rebuilds it afterwards, so your own skill edits stay listed. If a skill changed both here and in the remote, or the pull fails, it stops and leaves your library as it was.

Pass `--all` to include projects recorded in `~/.skilllab/projects.json`. SkillLab remembers a project after you change its configuration or successfully sync it. Run `skl sync` once in older projects to register them. Deleted projects and missing project files are skipped. No disk scan is performed. The command checks all project plans and installation destinations before applying changes. It rejects shared folders across scopes and external project links with `--all`. A later disk failure can still interrupt copying. Review `skl status --all` first, especially before using `--force`.

### `skl agents [name]...`

Shows which agents get this project's skills. With names, uses exactly those agents, then installs or removes copies to match. See [Agents](#agents).

| Option | Meaning |
| --- | --- |
| `--global`, `-g` | Use your global skills, and the default for new projects |
| `--force` | Replace or remove installed copies even if you edited them |

### `skl new <name>`

Creates `skills/<name>/SKILL.md` in your library. Names use lowercase letters, digits and hyphens, such as `go-code-review`.

### `skl import <folder>...`

Copies skill folders into your library. The skill is named by the `name` in its `SKILL.md`, whatever the folder is called. Check the files it lists before you push them.

| Option | Meaning |
| --- | --- |
| `--force` | Replace a different skill that has the same name |
| `--allow-secrets` | Import files even if they look like credentials |

### `skl push [name]...`

Pulls, rebuilds `index.json`, then commits and pushes your library.

It commits only `skills/` and `index.json`. If any skill is broken, it stops before committing anything.

Name skills to publish only those, and leave your other edits on this machine:

```sh
skl push go-code-review            # publish one skill
skl push go-code-review api-docs   # publish two
skl push                           # publish everything, as before
skl push go-code-review --dry-run  # show what would be published
```

With names, `skl push` checks only the named skills for mistakes and secrets, so a half-finished draft of another skill doesn't block a finished one. The published `index.json` lists only what is published, and `skl push` says which changed skills it left out. To publish a deleted skill's removal, name it too. A name that isn't in your library, or has nothing to publish, stops the push with a message.

| Option | Meaning |
| --- | --- |
| `-m "message"` | Write the commit message yourself |
| `--allow-secrets` | Push files even if they look like credentials |
| `--dry-run` | List what would be published and what would be left out, and change nothing |

### `skl index [path]`

Rebuilds `index.json` without committing. You rarely need it, because `skl push` does this for you.

### `skl doctor`

Checks your setup and says how to fix each problem it finds:

```text
$ skl doctor
[ok] git is installed (/usr/bin/git)
[ok] one skl on your PATH (/opt/homebrew/bin/skl)
[ok] ~/.skilllab/config.json can be read
[!!] library github.com/you/my-skills: 2 skills changed here but not published: api-docs, pdf
     fix: skl push
[ok] library github.com/you/my-skills: 8 skills, up to date
[ok] installed skills: 5 copies match your library
[ok] claude-code has the skilllab skill
[--] Cursor session hook is not installed (optional)
     add it: skl setup --cursor-hook
```

It checks that git is installed and only one `skl` is on your `PATH`, that `~/.skilllab/config.json` and the project's `.skilllab.json` can be read, that each library has no unpublished edits, broken skills, unpushed commits or unfinished merge, and that the installed skills match your library and weren't edited. For each agent that is turned on, it checks the `skilllab` skill and the optional hooks and note from `skl setup`.

It also asks each library's remote whether it has new changes, and SkillLab's own repo whether a newer `skl` is out. These need the network. If a library can't be reached, that is a problem; the version check is skipped quietly. `--offline` skips both.

`skl doctor` only reads. It never fixes anything, keeps going after a failed check, and works with no library or a broken config. `[!!]` is a problem and `[--]` an optional extra. It exits with 1 only when there is a problem. `--json` gives agents the same list, with each check's `name`, `status` (`ok`, `problem` or `optional`) and `fix`.

### `skl uninstall`

Removes everything `skl` added to this machine:

- the session hooks for Claude Code, Codex, Cursor, Qwen Code, Factory Droid, Kimi Code and Antigravity, and the note in `CLAUDE.md`
- every skill `skl` installed, globally and in every project it knows about
- the `.skl-backup` files
- `~/.skilllab`, with the clones of your skills repos

It keeps your own hooks and settings, skills that `skl` didn't install, each project's `.skilllab.json`, and your repo on GitHub. It deletes a settings file or folder only if nothing is left in it.

It shows the full list and asks first. Without a terminal it refuses unless you pass `--yes`. If something exists only on this machine, it lists it and removes nothing. That covers skill changes, commits and stashes that aren't on GitHub, files git ignores, edited installed copies, and your own files in `~/.skilllab`.

| Option | Meaning |
| --- | --- |
| `--dry-run` | Show what would be removed, and anything that would stop it. Changes nothing |
| `--yes`, `-y` | Remove without asking |
| `--force` | Also delete changes that aren't published |

`skl` can't see everything:

- **A project you moved or renamed.** It is listed as `not found`. Run `skl uninstall` inside that project to remove its copies.
- **Other Claude or Codex accounts.** It cleans the default folder and the one that `CLAUDE_CONFIG_DIR` or `CODEX_HOME` points to. Run it again with the variable set for each other account.
- **Changes on GitHub since the last update.** It compares with what this machine last saw there, and doesn't go online. If someone deleted the repo or rewrote its history, your copy here may be the only one.

It can't delete its own program, so it ends by showing how to do that.

### Several skills repos

`new`, `import`, `push` and `index` need to know which library to use. Pass `--source <repo>`, or run them from inside a skills repo.

## Files skl uses

| File | What it is |
| --- | --- |
| `.skilllab.json` | The skills, agents and skills repos a project uses. Commit it. |
| `.claude/skills/`, `.agents/skills/` | Installed copies. Git ignores the ones `skl` installed. |
| `.skilllab-managed` | Marks a copy `skl` installed. `skl` never changes a skill without it. |
| `~/.skilllab/config.json` | This machine's skills repos and global skills |
| `~/.skilllab/sources/` | Clones of your skills repos |
| `settings.json`, `CLAUDE.md` in Claude Code's folder | Changed only by `skl setup --hook` and `--claude-md`, after a yes. The folder is `$CLAUDE_CONFIG_DIR`, or `~/.claude`. |
| `hooks.json` in Codex's folder | Changed only by `skl setup --codex-hook`, after a yes. The folder is `$CODEX_HOME`, or `~/.codex`. |
| `~/.cursor/hooks.json` | Changed only by `skl setup --cursor-hook`, after a yes |
| `settings.json` in Qwen Code's folder | Changed only by `skl setup --qwen-hook`, after a yes. The folder is `$QWEN_HOME`, or `~/.qwen`. |
| `~/.factory/hooks.json` | Changed only by `skl setup --droid-hook`, after a yes |
| `~/.gemini/config/hooks.json` | Changed only by `skl setup --antigravity-hook`, after a yes, and only the hook named `skilllab` |
| `config.toml` in Kimi Code's folder | Changed only by `skl setup --kimi-hook`, after a yes, and only between the `# skl:begin` and `# skl:end` lines. The folder is `$KIMI_CODE_HOME`, or `~/.kimi-code`. |
| `settings.json.skl-backup`, `hooks.json.skl-backup` | Your original file, saved once before `skl` first changed it |

A `.skilllab.json` looks like this:

```json
{
  "sources": ["github.com/you/my-skills"],
  "agents": ["claude-code", "codex", "cursor"],
  "skills": ["go-code-review"]
}
```

## Fixing errors

Start with `skl doctor`. It runs the checks below together and says how to fix each problem it finds. If you still need help, look for the message in the table.

| Message | What to do |
| --- | --- |
| `nothing was removed, because these changes would be lost` | `skl uninstall` found work that is only on this machine. Publish it with `skl push`, copy it somewhere else, or delete it with `skl uninstall --force`. For an edited installed copy, run `skl import --force <path>`, `skl push`, then `skl sync` (`skl sync --global` for a global skill). |
| `no skills repo is set up yet` | Run `skl init --repo <url>`. |
| `skill not found` | Run `skl update`, then check the name with `skl list`. |
| `description is empty` | Fill in `description` in that skill's `SKILL.md`. |
| `frontmatter is not valid YAML` | Put quotes around the description. |
| `edited since it was installed` | Keep your edits with `skl import --force <folder>`, or drop them with `skl sync --force`. |
| `a skill with this name is already there and skl didn't install it` | Move or delete that folder, then try again. |
| `your skills repo already has a different <name>` | Use `skl import --force` to replace it, or change the `name` in your `SKILL.md`. |
| `these files look like they hold secrets` | Delete the files named, or use `--allow-secrets` if they are safe to share. If a secret was already pushed, replace it with a new one. |
| `unknown field` | Fix the spelling in the file named. If a newer `skl` wrote it, run `brew upgrade skl`. |
| `unknown agent` | Use a name from [Agents](#agents). If it was added in a newer `skl`, run `brew upgrade skl`. |
| `have a skill named` | Two of your repos have this skill. Choose one with `skl add <name> --source <repo>`. |
| `is not set up on this machine` | The project uses a skills repo you haven't added. If you trust it, run the `skl init` command shown. |
| `no .skilllab.json here` | Go to the project folder, or add its first skill with `skl add <name>`. |
| `your home folder is not a project` | Go into a project, or use `--global`. |
| `needs a yes` | `skl setup` is about to change your agent's files. Run it in a terminal to answer, preview with `--dry-run`, or add `--yes`. |
| `is not plain JSON`, `holds null`, `more than one JSON value` | Fix the file named (`settings.json` or `hooks.json`) by hand so it holds one JSON object, then run `skl setup` again. `skl` left it untouched. |
| `is not an object`, `is not a list` | A `hooks` entry in the file named has an unexpected shape. Fix it by hand; `skl` left the file untouched. |
| `already has a hook named "skilllab" that skl didn't add` | Rename your own hook in `~/.gemini/config/hooks.json`, then run `skl setup --antigravity-hook` again. `skl` left the file untouched. |
| `rather than a [[hooks]] list`, `rather than [[hooks]] entries` | Kimi Code's `config.toml` sets `hooks` in another way. Rewrite it as `[[hooks]]` entries, then run `skl setup --kimi-hook` again. `skl` left the file untouched. |
| `skl start marker with no end`, `skl end marker with no start`, `two skl start markers` | Someone edited the `skl` note in `CLAUDE.md`, or skl's block in Kimi Code's `config.toml`. Delete the leftover marker line, then run `skl setup --claude-md` or `skl setup --kimi-hook` again. |
| `--hook and --claude-md are for Claude Code`, `--codex-hook is for Codex`, `--cursor-hook is for Cursor`, `--qwen-hook is for Qwen Code`, `--droid-hook is for Factory Droid`, `--kimi-hook is for Kimi Code`, `--antigravity-hook is for Antigravity` | Turn that agent on with the `skl agents --global` command shown. |
| `if this repo and the remote have both changed` | Run `git pull --rebase` in the folder shown, fix any conflicts, then `skl push` again. |
| `changed on this machine and in the skills repo` | `skl update` stopped before changing anything. Follow the steps it shows to keep both edits, or to drop yours. |
| `couldn't download changes from the skills repo` | Check your network and access to the repo, then run `skl update` again. Nothing was changed. |

If an agent doesn't notice a new skill, start a new session. Codex shows only skill names by default, so ask for the skill by name if it doesn't pick it up.

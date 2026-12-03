---
title: 'Use the omnibar'
description: 'The omnibar is the one input box for finding sessions and starting new ones.'
---

# Use the omnibar

The omnibar is the one input box for finding sessions and starting new ones. Press **Cmd+K** (macOS) or **Ctrl+K** (Linux and Windows) from anywhere in the app. **Cmd+Shift+K** or **Ctrl+Shift+K** opens it directly on the creation form, and **n** opens it when you are not typing in a field.

## What you can type

The omnibar recognises the input as you type. Anything it does not recognise searches your sessions.

| Input | Example | What happens |
|---|---|---|
| Pull request URL | `https://github.com/acme/api/pull/42` | Creation form for a session on that pull request |
| Branch URL | `https://github.com/acme/api/tree/fix-login` | Creation form for that branch |
| Repository URL | `https://github.com/acme/api` | Creation form for that repository |
| GitHub shorthand | `acme/api` or `acme/api:fix-login` | Same as above, with an optional branch after `:` |
| Local path | `~/code/api`, `/srv/api`, `./api` | Creation form for that directory |
| Path and branch | `~/code/api@fix-login` | Creation form for that repository and branch. The separator is `@` |
| New session shortcut | `new/api` | Creation form with `api` as the repository search |
| Alias or workflow | `@name` | Uses a saved [alias](/stapler-squad/help/use-aliases/) or [workflow](/stapler-squad/help/use-saved-workflows/) |
| Launcher preset | `preset:<id>` | Fills the form from a preset in `launcher-presets.json` |
| Session type command | `/worktree`, `/dir`, `/existing`, `/oneoff`, `/project`, each optionally followed by a path | Picks the session type |
| Fan-out | `fanout 3: add retry logic` | Fills the first prompt and the variant count (2 to 5) |
| Backlog item | `backlog: flaky login test` | Starts a backlog item from that text |
| App command | `>theme dark`, `>go history`, `>shell ~/code/api` | Switches theme, navigates, or opens a terminal |

GitHub Enterprise URLs work the same way for hosts you have configured.

## Completion

- **Directories**: path input shows matching directories. **Tab** accepts the only match or extends to the common prefix.
- **Worktrees**: the **Existing branch** session type lists the repository's worktrees to pick from.
- **Aliases and workflows**: type `@` to list them, then **Tab** or **Enter** to accept one.
- **Slash commands**: in the **First Prompt** field, type `/` to complete project, user and built-in slash commands.

The agent program is not completed in the omnibar. Choose it from the **Program** list under **Advanced Options**. To get suggestions for programs and their command-line flags, use the [workflow form](/stapler-squad/help/use-saved-workflows/) or **Settings > General > Programs**.

## Keys

| Key | Action |
|---|---|
| Up and Down | Move through results and suggestions |
| Tab | Accept a suggestion. In the creation form with no suggestion list open, switch to the next session type |
| Enter | Choose the highlighted result, or submit when the form is complete |
| Cmd+Enter or Ctrl+Enter | Submit the creation form |
| Escape | Close the suggestion list, then return from the form to search, then close the omnibar |

## Create a session

1. Open the omnibar and enter a path, URL or alias.
2. Pick a session type: **New branch (isolated)**, **Existing folder** or **Temporary (no git)**. **More** adds **Existing branch** and **New Project**.
3. Enter a session name, and optionally a first prompt.
4. Press **Create Session**.

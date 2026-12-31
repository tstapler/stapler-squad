# Omnibar

The omnibar is the central command interface in stapler-squad. Open it with **⌘K** (macOS) or **Ctrl+K** (Linux/Windows) from anywhere in the app. **⌘⇧K** / **Ctrl+Shift+K** opens it on the creation form.

## What the Omnibar Does

The omnibar serves two purposes:

1. **Navigate** to an existing session by typing part of its name, branch, or path
2. **Create** a new session from a GitHub URL, a local path, an alias, or the creation form

## Auto-Detection Patterns

As you type, the omnibar detects the type of input. A GitHub URL, path or alias opens the creation form already filled in.

| Input | Example |
|---|---|
| Pull request URL | `https://github.com/acme/api/pull/42` |
| Branch URL | `https://github.com/acme/api/tree/fix-login` |
| Repository URL | `https://github.com/acme/api` |
| GitHub shorthand | `acme/api` or `acme/api:fix-login` |
| Local path | `~/code/api`, `/srv/api`, `./api` |
| Path with branch | `~/code/api@fix-login` (the separator is `@`) |
| New session shortcut (session name and branch `api`; no repository search) | `new/api` |
| Session type command | `/worktree`, `/dir`, `/existing`, `/oneoff`, `/project` |
| Launcher preset | `preset:<id>` (from `launcher-presets.json`) |
| Fan-out | `fanout 3: add retry logic` |
| Backlog item | `backlog: flaky login test` |
| App command | `>theme dark`, `>go history`, `>shell ~/code/api` |

Anything else searches your sessions.

A branch in a path, URL or shorthand is replaced by the session name unless you untick **Use session name as branch name**.

## Aliases and Workflows

Type `@` to list saved aliases and workflows.

- `@alias[:branch] [label] [--flags]` fills the creation form from an alias. The label becomes the session name. Manage aliases in **Settings → General → Aliases**.
- `@workflow-slug [input]` runs a saved [workflow](/workflows). If an alias and a workflow share a name, the workflow runs.

## Completion

As you type, the omnibar completes directories, aliases and workflows, and slash commands in the **First Prompt** field (type `/` at the start of a word). Project commands are offered only when the repository comes from an alias or a picked result, not from a typed path. To reuse a worktree, pick **Existing branch** and choose from the list. You select the agent program under **Advanced Options**.

## Keyboard Navigation

- **↑ / ↓**: move between suggestions; in the `@` list, through aliases and then workflows
- **Tab**: accept a suggestion; in the creation form with no list open, switch to the next session type
- **Enter**: accept the highlighted or top suggestion in an `@` or slash command list (press it again to submit after typing a whole command); otherwise choose the highlighted result, or submit a complete form
- **⌘↵** / **Ctrl+Enter**: submit the creation form
- **Escape**: close the list, then return to search, then close the omnibar. In the `@` list, `@par` goes back to `@`, then the input clears, then the omnibar closes

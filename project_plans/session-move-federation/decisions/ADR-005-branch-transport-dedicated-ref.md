# ADR-005: The branch travels as a dedicated create-only ref on `origin`; a host-to-host git bundle is an owner opt-in fallback

**Status**: Proposed (ref name and fork-change scope gated by spike SP-2, Story 0.2)
**Date**: 2026-12-10
**Related**: `research/pitfalls.md` G-1 to G-9, `research/stack.md` 4, `research/build-vs-buy.md` 3, `session/git/AGENTS.md`, requirements Open Question 2 and A-8.

**Update (2026-12-16)**: item 7's bundle fallback is superseded by pure-Go peer transports that need no fork change and no owner opt-in: a go-git packfile carried in the move bundle (`peer-bundle`) or copied by rsync (`rsync`), selected per move; `origin` stays the default. See `docs/explanation/session-move-code-transports.md`.

## Context

- Pause commits dirty work but does not push (`session/instance/instance.go:1429-1540`). A move needs the branch reachable on the target. `PushBranch` is `git push -u origin <branch>` with a fixed 60 s timeout (`session/git/worktree_git.go:151-157,596-603`).
- Pushing the user's branch name publishes WIP (CI triggers, review bots, secret scanning) and fails on protected or diverged branches; force-push is not acceptable (G-1, G-2).
- Policy: `session/git` is go-git (fork `tstapler/go-git`), match git's behaviour, fix the fork rather than work around it, never shell out except tests as an oracle (`AGENTS.md:6-20`). go-git has no bundle format, so a bundle path is a fork change (stack.md 4).
- Unknowns: whether the fork can fetch an origin-only branch into a fresh clone's new worktree, whether `FetchRequest` fetches a named refspec with the backend's auth, whether GitHub accepts pushes to a custom `refs/ssq/...` namespace.

## Decision

1. **Default: dedicated ref.** The source pushes the quiesced tip to `refs/ssq/moves/<move_id>` on `origin`, **create-only** (never force, never the session branch name, never the default branch; assert `branch != default` and the session prefix). The target fetches that ref and creates its local branch with the session's branch name (reusing an equal-sha branch, or fast-forwarding a stale one whose tip is an ancestor of the incoming tip, as on a return move), then adds the worktree at that tip. A local branch that is neither equal nor an ancestor is refused as `stale_tip_diverged`, naming both shas. The ref is deleted idempotently on every terminal state (finalized, aborted, rolled back, forced takeover); a failed deletion is retried by a sweeper and never blocks the state change. This exposes no normal branch, triggers no branch CI, and never collides.
2. **Fallback ref name.** If SP-2 shows GitHub rejects the custom namespace, use a branch `claudesquad/move/<move_id>` (still create-only, still deleted after finalize).
3. **Preflight in `prepare`, before the pane stops.** On the source: dry-run push permission; protected-branch detection by the dry-run result; refuse `main`/default; detect `.gitmodules` and unpushed submodule pointers (`+` status) and refuse; detect `filter=lfs` and check the target has `git lfs` and can fetch, else refuse or warn per capability. On the target: remote reachability and fetchability by a remote `List` (go-git equivalent of `ls-remote`), repo present or clonable by the GitHub-identity resolver (never a path supplied by the source), `base_commit_sha` present after fetch. Every failure is a named blocking `PreflightCheck` with a fix hint.
4. **Verification.** The manifest carries `TipSHA`; after fetch the target verifies equality and that `git status` is clean in the new worktree (a dirty fresh checkout signals a line-ending/case/filemode normalization mismatch and refuses to start). `core.autocrlf` and `core.ignorecase` differences between hosts are warnings.
5. **Ignored and untracked files.** Pause semantics commit tracked and untracked non-ignored files; ignored files (`.env`, build output, `node_modules`) are not carried by default. Preflight lists names only (capped at 20). A config allow-list `move.carry_ignored_globs` (default empty) names globs to carry in the bundle as `sidecar_file`-style members under the same caps; secrets never travel without that explicit opt-in. Never `git add -f`.
6. **Remote URLs and credentials.** Never carry remote URLs from the source; the target uses its own `origin`. Do not log URLs. Branch and ref names are validated before use in any API call.
7. **Git bundle fallback (owner opt-in, default off).** Config `move_settings.allow_bundle_transport=false`. When true and publishing is impossible, the bundle carries a `git_bundle` member (objects from `base_commit_sha` to tip); the target verifies prerequisites, fetches the base from `origin` if absent, or refuses with `base_commit_missing`. This requires a fork change (bundle write/read in `tstapler/go-git`, new `ssq/v5` tag, `README-SSQ.md`, update `docs/how-to/roll-back-go-git-fork.md`, steps at `session/git/AGENTS.md:44-55`); it is built only after the owner answers Q2 yes (Story 6.3 is conditional; no speculative fork change) and ships disabled. It never shells out to `git bundle`.
8. **API additions.** `session/git` gains context-aware `PushRef`, `FetchRef`, `ListRemoteRef` over the backend router (telemetry preserved) rather than calling go-git directly from the new leaf. If SP-2 shows the fork cannot fetch an origin-only branch, that is a fork change, not a workaround.

## Alternatives considered

| Alternative | Why rejected |
|---|---|
| Push to the session branch name | Publishes WIP, CI noise, protected/diverged failures; force-push temptation |
| Force-push or force-with-lease | Can destroy remote work; a move must never overwrite |
| `git` CLI shell-out for push or bundle | Forbidden by `session/git/AGENTS.md:19` |
| Git over the existing SSH remotes (push into the target's repo) | Splits the trust model (ssh keys vs peer approval) and bypasses the approval gate |
| Always carry a git bundle, never push | Needs a fork change for v1, size cost, shallow-clone and submodule complications; kept as opt-in |
| Copy the worktree files | Loses history and exactness; line-ending and case issues |

## Consequences

- Positive: the default path reuses the existing push machinery and fits the owner's A-8 assumption; WIP is not visible as a normal branch.
- Negative: still requires `origin` write access on the source and fetch access on the target; a private repo that must never receive the work needs bundle mode (Q2).
- A custom ref namespace may be unsupported on some hosts; the fallback branch name handles it.
- The ref is cleaned up after finalize; a stuck move leaves a ref that the orphan sweeper deletes on abort.

# Research: Jules Direct Dispatch

**Date:** 2026-12-13

## Current state (verified from source)

### Gate location
`web-app/src/lib/backlog/julesDispatchGate.ts:66-73`

```ts
if (!branch) {
  return {
    hidden: false,
    disabled: true,
    reason: "This item has no branch yet — spawn a local session (or push a branch) before dispatching to Jules.",
    branch,
  };
}
```

`branch` is derived at line 45: newest non-empty `worktreeBranch` across all linked sessions.
If the item has never had a local session, `branch = ""` and this gate fires.

### Why Jules needs a pushed branch (hard constraint)
Jules' `Sessions.create` API requires a `startingBranch` that is already on GitHub.
Jules runs on Google cloud VMs with no access to local worktrees.
This is documented in `project_plans/google-jules-integration/decisions/ADR-001-dispatch-and-poll-non-tmux-item-session.md`.
There is no Jules API endpoint to create branches — the branch must exist on the GitHub remote before `Sessions.create` is called.

### Backend branch validation
`server/services/julesrpc/jules_dispatch_service.go:104-115`
`NewJulesDispatchRequest` calls `jules.ParseGitHubBranchRef(branch)`, which rejects empty strings.
This means: the backend also enforces the branch-required constraint, not just the frontend gate.

### Dispatch RPC
`BacklogService.DispatchToJules` defined in `proto/session/v1/backlog.proto:1840`.
`DispatchToJulesRequest` (lines 1079-1085): `item_id string`, `branch string`, `prompt string`.
No field for "create branch if missing" currently exists.

### Existing branch-push infrastructure
`session/git` (go-git wrapper) already handles branch creation and push.
`julesrpc` imports `session/repopath` and `github`, giving it access to repo path and GitHub auth.
PR polling and egress consent already use the stored GitHub token, so branch-push credentials are available without new plumbing.

## Approaches considered

### Option A: Backend auto-creates branch (recommended)
- Frontend: Remove the "no branch" disabled gate; pre-fill dialog with a generated branch name when no session branch exists
- Backend: Accept new proto field `create_branch_if_missing bool`; if set, generate a branch name from the item slug, push it off the repo default HEAD, then call Jules `Sessions.create` with that branch
- Pros: One click from item detail to Jules; transparent to user; works without any session infrastructure
- Cons: Backend needs git push credentials (already available via GitHub token); branch shows up in GitHub without meaningful content (empty commits vs. ref-only push)
- Risk: Pushing off default HEAD without any item-specific context — Jules will work from that exact commit, which is correct (Jules adds its own commits)

### Option B: Free-text branch field, user enters manually
- Remove the frontend gate; show the branch field as editable in the dialog with placeholder "e.g. main or jules/my-feature"
- Backend verifies the branch exists on the remote before calling Jules
- Pros: Simple frontend change; user retains control
- Cons: User must know a valid branch name; still doesn't solve "I want Jules to work from scratch"
- Verdict: Good complement to Option A, but insufficient alone for first-time dispatch

### Option C: Thin "stub branch" push via GitHub API (no go-git)
- Use GitHub REST API (`POST /repos/{owner}/{repo}/git/refs`) to create a ref pointing to the default branch SHA — no content change, no commit, just a new ref
- Pros: No go-git complexity; uses existing GitHub API client; atomic and idempotent
- Cons: Requires knowing the default branch SHA (one API call); still needs GitHub push permission
- Verdict: Simpler than go-git for this use case; preferred over Option A's git-based push

## Recommended approach: Option C + updated frontend gate

**Branch creation mechanism:** Use GitHub REST API to create a ref (`POST /repos/{owner}/{repo}/git/refs`) pointing to the default branch's HEAD SHA. This is simpler than go-git, is already within the existing github package's capability, and creates a lightweight ref with no spurious commits.

**Frontend change:** 
- When `branch` is empty, return a gate that is `disabled: false` with `branch = ""` and a new field `needsBranchCreation: true`
- The dialog shows a note "Jules will start from main — a new branch will be created for this item" with the auto-suggested branch name visible and editable

**Backend change:**
- Add `create_branch_if_missing bool` to `DispatchToJulesRequest` proto message
- In `NewJulesDispatchRequest`, when `create_branch_if_missing = true`, allow empty branch (generate from item ID)
- In `JulesDispatchService.DispatchToJules`, before calling Jules `Sessions.create`, if `create_branch_if_missing` and no branch was given: resolve default branch SHA via GitHub API, create ref `refs/heads/jules/{item_slug}`, then proceed with that branch name

**Gate precedence after change:**
feature off (hidden) → no key → Jules session already open → enabled (branch optional, auto-created if missing)

## Branch naming convention

Suggested format: `jules/{item-id-short}` where `item-id-short` is the first 12 chars of the base62 item ID. Example: `jules/bl_01M9Q7OQNMS`. This is unique, memorable, and clearly scoped to Jules.

User can override in the dialog before confirming.

## Risk: GitHub ref creation permissions
The existing GitHub token is used for PR polling. Creating refs requires `contents: write` scope. If the token only has `contents: read`, branch creation will 403. Mitigation: check permissions at dispatch time and return a clear error. The existing `checkEgressConsent` guard is a natural place to add a capability check, or surface a dedicated error message.

## Related prior art in this codebase
- `github/pr_handler.go` — existing pattern for GitHub REST API calls via `newGHRequestForHostWithToken`
- `session/git/` — go-git branch/push plumbing (alternative to GitHub API)
- `server/services/julesrpc/jules_dispatch_service.go:276-310` — existing guard sequence to extend

## Items not requiring research
- Egress acknowledgement and spend guards: carry forward unchanged
- JulesDispatchDialog UI: branch field already exists; minor label/note change only
- JulesSessionPoller: unaffected (polls by Jules session ID regardless of how branch was created)

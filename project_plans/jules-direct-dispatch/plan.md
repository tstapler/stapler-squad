# Implementation Plan: Jules Direct Dispatch

**Date:** 2026-12-13

## Overview

Remove the branch-required gate from the Jules dispatch flow by auto-creating a GitHub ref when the user dispatches an item with no prior branch. The user experience becomes: open any backlog item → click "Dispatch to Jules" → confirm branch name and prompt → Jules session starts. No local session required.

The key insight is that Jules only needs a GitHub ref to exist — it doesn't need any item-specific commits. Creating a ref pointing to the default branch HEAD is a lightweight, atomic GitHub API call that satisfies Jules' `startingBranch` constraint.

---

## Epic 1: Backend — Branch Auto-Creation in Dispatch Path

### Story 1.1: Proto extension
**File:** `proto/session/v1/backlog.proto`

Add `bool create_branch_if_missing = 4;` to `DispatchToJulesRequest` (line 1085, next field number).
Add `string created_branch = 2;` to `DispatchToJulesResponse` to surface the auto-generated branch name back to the UI.

Run `make proto-gen` after.

### Story 1.2: Branch slug utility
**File:** `jules/branch_slug.go` (new)

```go
// SuggestBranchName returns a jules/{prefix} branch name derived from an item ID.
// Format: jules/{first-12-chars-of-item-id-stripped-of-bl_-prefix}
// Example: "bl_01M9Q7OQNMS0PF1J2A57Q9GFZK" -> "jules/01M9Q7OQNMS0"
func SuggestBranchName(itemID string) string { ... }
```

Unit tested in `jules/branch_slug_test.go`.

### Story 1.3: GitHub ref creation function
**File:** `github/create_ref.go` (new)

```go
// CreateRef creates a lightweight GitHub ref (branch) pointing to baseSHA.
// Uses newGHRequestForHostWithToken (norawghrequest rule).
// Returns the branch name on success, error on 403/422/conflict.
func CreateRef(ctx context.Context, owner, repo, branchName, baseSHA string) error { ... }
```

Companion: `github/get_default_branch.go` — `GetDefaultBranchSHA(ctx, owner, repo) (sha string, err error)` to resolve the HEAD commit to point the new ref at.

Both functions follow the `norawghrequest` rule: requests are built via `newGHRequestForHostWithToken`.

### Story 1.4: Extend NewJulesDispatchRequest
**File:** `server/services/julesrpc/jules_dispatch_service.go`

Extend `JulesDispatchRequest` struct:
```go
type JulesDispatchRequest struct {
    ItemID              string
    Branch              jules.GitHubBranchRef  // may be zero-value when CreateBranchIfMissing
    Prompt              string
    CreateBranchIfMissing bool
    SuggestedBranchName string  // non-empty when CreateBranchIfMissing; user-editable in dialog
}
```

Extend `NewJulesDispatchRequest` to accept the new proto fields: when `create_branch_if_missing = true`, skip `ParseGitHubBranchRef` and instead store the suggested name.

### Story 1.5: Auto-branch creation in dispatch handler
**File:** `server/services/julesrpc/jules_dispatch_service.go`

In `DispatchToJules`, after the existing guard sequence (mutex → open-session check → egress consent → spend guards → blocker gate), add:

```go
if req.CreateBranchIfMissing {
    branchName, err := d.createBranchForItem(ctx, item, req.SuggestedBranchName)
    if err != nil {
        return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("jules: auto-branch creation failed: %w", err))
    }
    req.Branch, _ = jules.ParseGitHubBranchRef(branchName)
}
```

`createBranchForItem` (private method on `JulesDispatchService`):
1. Resolve repo owner/name from item's repo URL (uses existing `repopath` helpers).
2. Call `github.GetDefaultBranchSHA(ctx, owner, repo)`.
3. Call `github.CreateRef(ctx, owner, repo, req.SuggestedBranchName, sha)` — idempotent: 422 "already exists" is treated as success.
4. Return the branch name.

Error from `CreateRef` with status 403 → return a user-visible error: "Jules branch creation requires write access to the repository. Check your GitHub token's permissions."

### Story 1.6: Return created branch in response
**File:** `server/services/julesrpc/jules_dispatch_service.go`

Populate `DispatchToJulesResponse.created_branch` with the auto-generated branch name so the frontend can display it in a post-dispatch confirmation.

---

## Epic 2: Frontend — Gate and Dialog Updates

### Story 2.1: Update resolveJulesDispatchGate
**File:** `web-app/src/lib/backlog/julesDispatchGate.ts`

Extend `JulesDispatchGate`:
```ts
export interface JulesDispatchGate {
  hidden: boolean;
  disabled: boolean;
  reason: string | null;
  branch: string;
  needsBranchCreation: boolean;  // true when branch="" and auto-create will be used
  suggestedBranch: string;       // the auto-generated branch name for the dialog
}
```

Change the "no branch" block:
```ts
// Before (disabled gate):
if (!branch) {
  return { hidden: false, disabled: true, reason: "...", branch };
}

// After (enabled with needsBranchCreation):
const needsBranchCreation = !branch;
const suggestedBranch = needsBranchCreation ? suggestBranchName(item.id) : "";
return { hidden: false, disabled: false, reason: null, branch: branch || suggestedBranch, needsBranchCreation, suggestedBranch };
```

Add `suggestBranchName(itemId: string): string` utility (mirrors `jules.SuggestBranchName` in Go):
```ts
export function suggestBranchName(itemId: string): string {
  const stripped = itemId.replace(/^bl_/, "");
  return `jules/${stripped.slice(0, 12)}`;
}
```

Update gate unit tests in `julesDispatchGate.test.ts`.

### Story 2.2: Update JulesDispatchDialog
**File:** `web-app/src/components/backlog/JulesDispatchDialog.tsx`

When `gate.needsBranchCreation` is true:
- Pre-fill the branch field with `gate.suggestedBranch` (editable)
- Show an info callout below the branch field: "No branch found for this item. Jules will start from your repo's default branch. You can rename the branch above."
- Pass `create_branch_if_missing: true` and `suggested_branch_name: branchValue` in the `dispatchToJules` call

When `gate.needsBranchCreation` is false (existing branch): behavior unchanged.

### Story 2.3: Post-dispatch display
**File:** `web-app/src/components/backlog/JulesDispatchDialog.tsx`

If `DispatchToJulesResponse.created_branch` is non-empty, show a success note: "Branch jules/01M9Q7... was created and Jules is now running."

---

## Epic 3: Tests

### Story 3.1: Backend unit tests
**File:** `server/services/julesrpc/jules_dispatch_service_test.go`

New test cases:
- `TestDispatchToJules_AutoBranch_Success`: fake `github.CreateRef` returns nil; verify Jules `Sessions.create` receives the generated branch name; verify `ItemSession` has the right branch recorded.
- `TestDispatchToJules_AutoBranch_CreateRefFails403`: fake returns 403; verify `CodeInternal` with permission error message.
- `TestDispatchToJules_AutoBranch_CreateRefConflict`: 422 "already exists" treated as success (idempotent).

### Story 3.2: GitHub API helper tests
**File:** `github/create_ref_test.go`

Test `CreateRef` with httptest server stubs for 201 (success), 422 (conflict), 403 (auth failure).

### Story 3.3: Frontend unit tests
**File:** `web-app/src/lib/backlog/julesDispatchGate.test.ts`

New cases:
- No sessions → `needsBranchCreation: true`, `disabled: false`, `branch = "jules/{slug}"`
- Sessions exist without worktreeBranch → same as no sessions
- Sessions with worktreeBranch → `needsBranchCreation: false`, existing behavior

**File:** `web-app/src/lib/backlog/julesDispatchGate.test.ts`
- `suggestBranchName("bl_01M9Q7OQNMS0PF1J2A57Q9GFZK")` → `"jules/01M9Q7OQNMS0"`

---

## Adversarial Review

**Q: What if the user's GitHub token lacks `contents: write`?**
Addressed in Story 1.5: 403 from `CreateRef` surfaces a clear error message. No silent failure.

**Q: What if the item has no resolved repo URL?**
`repopath` resolution already handles this for existing Jules dispatch (egress check). If the repo is unknown, the egress-consent guard fires before auto-branch creation is attempted.

**Q: Race: two dispatches create the same branch simultaneously?**
The in-process mutex (line 226 of dispatch service) and the persisted open-session check (line 253) ensure at most one dispatch per item is in flight. The `CreateRef` 422-as-success makes the race idempotent at the GitHub layer regardless.

**Q: Does a Jules session starting from default HEAD make sense if the item has code context elsewhere?**
Jules always works from the branch HEAD it is given. Starting from main/default is intentional for items without prior code work — Jules will make a new branch with its changes on top. This is the same starting point a human would use for a fresh task.

**Q: Is the TS `suggestBranchName` duplicating the Go version?**
Yes, by design: the frontend needs to show the suggested name before the RPC call, so it must generate the same string the backend will use. The algorithm is trivial enough that duplication is preferable to an extra RPC round-trip. A comment in both files cross-references the other.

**Q: norawghrequest rule compliance?**
Addressed in Story 1.3: `CreateRef` and `GetDefaultBranchSHA` use `newGHRequestForHostWithToken`. Verified by linter.

---

## Sequencing

1. Epic 1 (backend) — no UI changes needed; can ship and dark-test via RPC directly
2. Epic 2 (frontend) — depends on Epic 1's proto field being available
3. Epic 3 (tests) — written alongside respective epics, not after

No feature flag needed: the change is fully backwards-compatible (existing dispatch with a branch is unchanged; the new auto-create path only fires when `create_branch_if_missing = true`, which only the updated frontend sends).

---

## Files changed summary

| File | Change |
|---|---|
| proto/session/v1/backlog.proto | Add two fields to request/response |
| jules/branch_slug.go | New: SuggestBranchName |
| jules/branch_slug_test.go | New: unit tests |
| github/create_ref.go | New: CreateRef |
| github/get_default_branch.go | New: GetDefaultBranchSHA |
| github/create_ref_test.go | New: httptest stubs |
| server/services/julesrpc/jules_dispatch_service.go | Extend struct, handler, createBranchForItem |
| server/services/julesrpc/jules_dispatch_service_test.go | New test cases |
| web-app/src/lib/backlog/julesDispatchGate.ts | needsBranchCreation, suggestBranchName |
| web-app/src/lib/backlog/julesDispatchGate.test.ts | New cases |
| web-app/src/components/backlog/JulesDispatchDialog.tsx | Info callout, pass new fields |

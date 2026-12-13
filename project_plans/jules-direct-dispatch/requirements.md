# Requirements: Jules Direct Dispatch

**Item ID:** 51f5bda2-b7d3-4649-9f0d-fd78592b7f66  
**Project name:** `jules-direct-dispatch`  
**Date:** 2026-12-13

## Problem Statement

Dispatching a backlog item to Jules requires a branch to already exist (from a prior local session). The gate in `web-app/src/lib/backlog/julesDispatchGate.ts:66-73` blocks dispatch with "This item has no branch yet — spawn a local session (or push a branch) before dispatching to Jules." This forces users through an unnecessary local session creation step before they can offload work to Jules. The desired UX is: select an item, click Dispatch to Jules, done.

The constraint is real: Jules' `Sessions.create` API requires a `startingBranch` that is already pushed to GitHub. The branch cannot be local-only. The fix must satisfy this requirement without removing the validation.

## Screenshot Context

The attached image shows a backlog item in Idea state with a "Dispatch to Jules" button that is visible but dimmed, accompanied by the branch-required explanation text. The button is not hidden — it is blocked. This means the gate fires at the "disabled" tier, not "hidden" tier.

## Goal

Enable users to dispatch a backlog item to Jules without having to start a local autonomous session first. The system should handle branch creation transparently, or give users a simple alternative path that works from the backlog item detail view.

## Acceptance Criteria

### AC-1: Auto-branch creation for direct Jules dispatch
When a user clicks "Dispatch to Jules" on an item that has no existing branch, the system offers to create and push a new branch from the repo default branch (main/master), then proceeds with Jules dispatch. The user does not need to start a local session.

### AC-2: Branch name suggested, user can override
The auto-created branch name is suggested from the item ID/title (e.g., jules/bl_01M9Q7... or a slugified title prefix), and the user can override it in the dispatch dialog before confirming.

### AC-3: Backend creates and pushes the branch on demand
A new server-side path in the Jules dispatch flow can create a git branch off the repo default HEAD and push it to the upstream GitHub remote when no existing branch is provided. This uses the existing session/git infrastructure (go-git).

### AC-4: Existing items with a branch are unaffected
The existing dispatch flow for items that already have a worktree branch continues to work as before. No regression to the happy path.

### AC-5: Egress acknowledgement and spend guards still apply
The auto-branch creation path goes through all existing egress-consent, concurrency, and daily-cap checks. It does not bypass safety guards.

### AC-6: Error feedback if branch creation fails
If the auto-branch push fails (permissions, network, auth), the UI shows a clear, actionable error — not a spinner that hangs.

### AC-7: Manual branch name entry in dialog
The JulesDispatchDialog allows the user to enter a free-text branch name. If the named branch does not yet exist on the remote, the backend creates and pushes it. This is the same code path as AC-3, surfaced in the existing dialog UI.

### AC-8: Dispatch not gated on item status
Once the branch problem is solved, an item does not need to be in ready state to dispatch. The gate should only block on: Jules not enabled, no API key, existing open Jules session. Status gating is advisory only.

## Out of Scope

- Connecting the GitHub repo to Jules (one-time setup) — still manual at jules.google.com.
- Surfacing Jules sessions in the main sessions list (tracked separately).
- Autonomous/steering mode for Jules sessions (Jules is always fire-and-forget).
- Support for self-hosted GitHub Enterprise.

## Related Files

| File | Role |
|---|---|
| web-app/src/lib/backlog/julesDispatchGate.ts | Gate logic (lines 43-73) — the branch check is here |
| web-app/src/components/backlog/detail/ActionsSection.tsx | Button rendering (lines 231-245) |
| web-app/src/components/backlog/JulesDispatchDialog.tsx | Dispatch dialog (branch field, prompt field) |
| web-app/src/components/backlog/BacklogItemDetail.tsx | Gate resolved at line 307 |
| server/services/julesrpc/jules_dispatch_service.go | Backend handler (lines 222+), branch validation at line 104 |
| proto/session/v1/backlog.proto | DispatchToJules RPC at line 1840; request at lines 1079-1085 |
| session/git/ | go-git wrapper — branch push plumbing |

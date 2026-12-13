# Validation: Jules Direct Dispatch

**Date:** 2026-12-13

## AC Checklist

| AC | Criterion | How to verify |
|---|---|---|
| AC-1 | Auto-branch creation when no session branch exists | Unit test `TestDispatchToJules_AutoBranch_Success`; manually open an item with no sessions, click Dispatch to Jules, observe Jules session starts without a prior local session |
| AC-2 | Branch name suggested and editable | `suggestBranchName` unit test; manually verify the dialog pre-fills with `jules/{slug}` and the field is editable |
| AC-3 | Backend creates and pushes branch on demand | `github/create_ref_test.go` with httptest stubs; integration test against a test repo (optional) |
| AC-4 | Existing items with a branch unaffected | Existing `julesDispatchGate.test.ts` cases continue to pass; regression test with an item that has a session branch |
| AC-5 | Egress acknowledgement and spend guards apply | `TestDispatchToJules_AutoBranch_Success` verifies egress check runs before `createBranchForItem`; spend guard order preserved |
| AC-6 | Error feedback on branch creation failure | `TestDispatchToJules_AutoBranch_CreateRefFails403`; manually: revoke GitHub token write scope, observe permission error message |
| AC-7 | Manual branch name entry | Dialog branch field remains editable; existing behavior when user modifies the value is preserved |
| AC-8 | Dispatch not gated on item status | Not implemented: the dialog opens for an Idea item, but submit stays disabled with the reason shown until the server would accept the item |

## Potential failure modes

| Risk | Likelihood | Mitigation |
|---|---|---|
| GitHub token lacks `contents: write` | Medium | 403 → clear error message (Story 1.5); doc note in `docs/how-to/dispatch-work-to-google-jules.md` |
| `suggestBranchName` produces a name that conflicts with an existing branch | Low | `CreateRef` 422 is treated as success (idempotent); Jules uses whatever is on that branch |
| Item has no resolvable repo URL | Low | Egress-consent guard fires first with existing error; never reaches auto-branch path |
| Proto field number collision | None | Story 1.1 uses next available field number (4 for request, 2 for response); verified against proto |
| TS and Go slug algorithms diverge | Low | Comment in both files cross-references; tested explicitly with the same input string |

## CI gates that must pass

- `make lint` (depguard: new github/ functions imported only where allowed; norawghrequest: verified)
- `make test` (new unit tests in julesrpc and github packages)
- Frontend: `bunx jest --testPathPatterns="julesDispatchGate"` and `JulesDispatchDialog`
- `make proto-gen` produces no diff after adding proto fields
- `make gazelle` produces no diff after new Go files

## Manual smoke test

1. Reset: open an item with no linked sessions.
2. Click "Dispatch to Jules" — dialog opens (button not disabled).
3. Dialog shows info callout: "No branch found ... Jules will start from your repo's default branch."
4. Branch field pre-filled with `jules/{slug}`; rename it to `jules/test-direct-dispatch`.
5. Click Dispatch.
6. Observe: item moves to `in_progress`; Sessions section shows a Jules session row.
7. Wait for Jules poll cycle (up to 2 min); observe PR URL appears or error state shown.
8. Confirm: GitHub shows branch `jules/test-direct-dispatch` created from default HEAD.

## Rollback
No feature flag is introduced. Rollback is a revert of the PR. The backend change is guarded by `create_branch_if_missing = true` — existing clients sending the old proto shape (field absent, defaults to `false`) follow the unchanged code path.

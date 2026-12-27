# Adversarial Review: fix-stuck-connecting-overlay

**Date**: 2026-11-30
**Verdict**: CONCERNS

## Blockers

*(None)*

## Concerns

- [ ] **Hook call order violation risk in Task 1.1.1a**: The plan says to add `if (!active) return null` AFTER `useTerminalConnectionStatuses` but BEFORE the render. However, the plan also says `if (!active || pending.length === 0) return null` — this combined form is AFTER the hook call, which is correct. But the narrative describing the placement is ambiguous ("after `const pending = items.filter(...)`"), which could confuse an implementer. The combined form `if (!active || pending.length === 0) return null` is correct ONLY if `useTerminalConnectionStatuses` is called before the guard. If the implementer reads the description literally and puts the guard BEFORE the hook, they'll get a React hooks rules violation at runtime. — Recommendation: Clarify in the task that the guard goes AFTER all hook calls; provide the exact line position with before/after context.

- [ ] **Missing test file path is unverified**: Task 1.1.1b says "or create if missing" for the test file but doesn't verify whether `ConnectingPlaceholder.test.tsx` currently exists. If it doesn't exist, the XS estimate is incorrect (creating test infrastructure takes more effort). — Recommendation: Before or during implementation, run `find web-app/src -name "*ConnectingPlaceholder*test*" -o -name "*test*ConnectingPlaceholder*"` to confirm whether the test file exists; if not, budget accordingly.

- [ ] **Requirement AC #3 (window-switch overlay appears)**: The plan correctly identifies that React prop changes trigger re-render automatically. However, `ConnectingPlaceholder` reads `useTerminalConnectionStatuses(sessionIds)` which uses `useSyncExternalStore`. On window switch, `active` flips to `true`. If `TerminalOutput` has not yet published to the status store (session was cold, never connected), the status defaults to `"connecting"` and the overlay correctly appears. But the plan doesn't verify the timing: could there be a render where `active=true` but the statuses haven't been read yet? `useSyncExternalStore` synchronously reads state during render, so there's no async gap. This is fine, but the plan should state this explicitly so the implementer doesn't add unnecessary state synchronization. — Recommendation: Add a one-sentence note in the task confirming `useSyncExternalStore` reads synchronously.

## Minors

- **~~Failed sessions show "Connecting…" text~~** *(RETRACTED — INCORRECT)*: Reading the actual `ConnectingPlaceholder.tsx` source (lines 42-55) confirms the component already renders `"Could not connect to {title}"` + `<RetryButton>` for `failed` sessions, NOT `"Connecting {title}..."`. The `pending.map()` has an explicit branch for `item.status === "failed"` with a `data-testid="connecting-placeholder-failed"` div. This minor is not applicable.

- **Acceptance Criterion #5 (announcements unchanged)**: The plan correctly states `useConnectingAnnouncements` behavior is preserved. But there's no corresponding test task for accessibility behavior — the test suite for `useConnectingAnnouncements` should be run as part of CI verification. If there's no existing test for it, that's a pre-existing gap, not introduced by this change.

- **XS cost class may be underestimated if test file doesn't exist**: Creating a test file from scratch (mocking `useTerminalConnectionStatuses`, `useConnectingAnnouncements`) typically requires more tokens than updating an existing test. The estimate note in the plan mentions the overrun checkpoint, but it should be more specific about what "creating from scratch" entails.

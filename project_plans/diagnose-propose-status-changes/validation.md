# Validation Report: Diagnose & Nudge — Propose Status Changes

## AC Coverage Matrix

| AC | Description | Plan Coverage | Verdict |
|---|---|---|---|
| AC-1 | `suggest_workflow_action` accepts `target_status` | T1.1a (DTO), T1.2a (proto), T1.3a (MCP tool + validation), T1.3b (wire through storage) | ✅ COVERED |
| AC-2 | Apply button on `transition_status` suggestion cards | T2.2a (Apply button conditional on `actionType=transition_status && targetStatus`) | ✅ COVERED |
| AC-3 | Apply confirmation modal (ModalFrame, item title, target_status, recommendation, Confirm/Cancel) | T2.3a (`StatusChangeConfirmModal`), T2.4a (archive routing: `archived` → `archiveBacklogItem`) | ✅ COVERED |
| AC-4 | Apply dismisses suggestion on success | T2.4a (success path calls `onDismiss(pendingSuggestion.suggestionId)`) | ✅ COVERED |
| AC-5 | Error handling on Apply (modal stays open, error shown, no dismiss) | T2.3a (`error` state, `role="alert"` div, rethrow propagation), T2.4a (error propagated to modal) | ✅ COVERED |
| AC-6 | `WorkflowSuggestionsSection` in `BacklogItemPanel` with full Apply/Dismiss | T3.1a (renders section with all wired props behind feature flag) | ✅ COVERED |
| AC-7 | Review queue entry badge when pending `transition_status` suggestion | T3.2a (notification dot on BacklogItemPanel toggle button, visible in dense layout) | ✅ COVERED (panel indicator; nav-badge deferred) |
| AC-8 | Feature flag gates Apply (AC-2–5) and BacklogItemPanel section (AC-6) | T3.1a + T3.2a explicitly gate behind `diagnose-session-panel` flag; Apply is activated via opt-in `onApply` prop only provided by flag-gated callers | ✅ COVERED |
| AC-9 | Golden test hash passes | T1.4a (must land in same PR as T1.3a) | ✅ COVERED |
| AC-10 | Tests (modal unit, section unit, panel unit, Go MCP unit) | T1.5a (Go), T2.6a (modal + section), T3.3a (panel) | ✅ COVERED |

**Result: All 10 ACs covered. No gaps.**

---

## AC-7 Scope Note

AC-7 says "the session's queue entry shows a visual indicator." The plan implements this as a notification dot on the `BacklogItemPanel` collapse toggle button, which is visible in the dense review-queue layout even when the panel is collapsed. This satisfies the intent ("operator knows a decision is waiting before opening the detail") without a `ReviewItem` proto extension (which the build-vs-buy research explicitly deferred).

A full nav-level badge (appearing in `ReviewQueueNavBadge` itself, before the operator even enters the queue) would require `ReviewItem` proto extension and is tracked as a follow-up item.

---

## Dependency Validation

- **T1.4a depends on T1.3a**: Golden test must be updated in the same PR as the tool schema change. No gap — these are E1 and listed as a single epic.
- **T2.3a depends on T2.2a**: `StatusChangeConfirmModal` is imported and rendered by `WorkflowSuggestionsSection`. Build order: T2.2a → T2.3a → T2.4a.
- **T2.5a depends on T2.4a**: `BacklogItemDetail` passes new props to `WorkflowSuggestionsSection`. Can only wire after T2.4a defines the prop interface.
- **T3.1a depends on T2.4a**: `BacklogItemPanel` uses `WorkflowSuggestionsSection` with the same prop interface.
- **T2.6a and T3.3a can be written alongside their implementation tasks** (no sequential dependency on each other).
- **No circular dependencies.**

---

## Out-of-Scope Verification

Requirements list as out of scope:
- Proposing changes to item description, priority, or labels — plan only adds `target_status`; no other fields. ✓
- Auto-applying suggestions without user confirmation — all apply flows go through `StatusChangeConfirmModal`. ✓
- Surfacing suggestions on notifications page or as toast notifications — plan makes no changes to the notification system. ✓
- MCP tool for `set_config` or `operator_note` apply flows — plan only extends `transition_status`. ✓

---

## Risk Validation

| Risk | Plan Coverage | Verdict |
|---|---|---|
| Wrong RPC used for `archived` target | T2.4a: explicit `targetStatus === "archived"` branch + test in T2.6a | ✅ |
| CAS failure not surfaced | T2.3a: modal stays open, `role="alert"` error, suggestion not dismissed | ✅ |
| Golden test not updated | T1.4a is explicit task in E1 | ✅ |
| jscpd duplication gate | Single shared `StatusChangeConfirmModal` component | ✅ |
| Unknown `target_status` from agent | T1.3a: `domain.BacklogStatusFromString` validation at MCP boundary | ✅ |
| Feature flag mid-operation unmount | T2.3a: `dismissible={!busy}` prevents Escape race; flag is session-level (doesn't toggle mid-operation) | ✅ |

---

## Verdict

**CLEAN** — all ACs covered, all out-of-scope items respected, no blocking risks unaddressed. Ready for implementation.

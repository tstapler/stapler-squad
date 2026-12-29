# Requirements: fix-e2e-omnibar-labels

**Item ID:** 66f34cc8-7d2d-4c36-87c9-c3c4eb757b8b  
**Category:** chore (test maintenance)  
**Priority:** P2 — 90 baseline-fail rows in `next-e2e-baseline.json` block future baseline comparisons and mask real regressions

---

## Problem Statement

After PR #1166 redesigned the omnibar / new-session UI, 90 baseline rows across 10 spec files
began failing because their locators target the **pre-redesign** ARIA labels and radio-button
copy. The specs time out (10–15 s per failing assertion) rather than producing useful signal,
making the baseline diff noisy and hiding genuine regressions underneath.

---

## Root Cause (Evidence)

Verified against a Bun build in test mode: the omnibar (Ctrl+Shift+K) now exposes the
following session-type radio options via `SessionTypeRadioGroup` in
`web-app/src/components/sessions/OmnibarCreationPanel.tsx`:

| `value` | Current UI label | Old spec label |
|---|---|---|
| `new_worktree` | "New branch (isolated)" | "New Worktree" |
| `directory` | "Existing folder" | "Directory" |
| `existing_worktree` | "Existing branch" | "Use Worktree" |
| `one_off` | "Temporary (no git)" | (no matching old label) |
| `new_project` | "New Project" | "New Project" (still correct, but now hidden behind "More" toggle) |

Additional mismatches found across the 10 failing spec files:
- `alias.spec.ts` and `omnibar-backlog-intent-confirm.spec.ts` open the omnibar via
  `page.getByText("New Session").click()` — the button text exists in `Header.tsx` but
  navigating by visible text is fragile; using `Ctrl+Shift+K` or `data-testid` is preferred.
- `touch-targets.spec.ts` (18 rows) uses `page.waitForSelector('[aria-label="Search sessions"]',
  { timeout: 15000 })` at mobile viewports; the mobile layout may not render the list-view
  search input that carries that aria-label (it is in `SessionList.tsx` and `SessionBoard.tsx`,
  which may not be active on all mobile routes).
- `session-creation-async.spec.ts` also uses `input[aria-label="Search sessions"]` as a
  post-hydration readiness signal before pressing Ctrl+Shift+K.

---

## Affected Spec Files

| File | Failing rows |
|---|---|
| `alias.spec.ts` | 4 |
| `launcher-presets.spec.ts` | 2 |
| `omnibar-backlog-intent-confirm.spec.ts` | 2 |
| `one-off-session.spec.ts` | 8 |
| `session-create-directory.spec.ts` | 14 |
| `session-create-existing-worktree.spec.ts` | 14 |
| `session-create-new-project.spec.ts` | 22 |
| `session-create-new-worktree.spec.ts` | 4 |
| `session-creation-async.spec.ts` | 2 |
| `touch-targets.spec.ts` | 18 |
| **Total** | **90** |

---

## Acceptance Criteria

### AC1 — Radio-label locators updated
All 10 spec files use current omnibar radio-button copy:
- `"New branch (isolated)"` for `new_worktree`
- `"Existing folder"` for `directory`
- `"Existing branch"` for `existing_worktree`
- `"Temporary (no git)"` for `one_off`
- `"New Project"` still correct but test must click "More" / expand advanced section first

### AC2 — Advanced-type tests expand the section before asserting
Any test targeting `existing_worktree` or `new_project` radios clicks the "▾ More" toggle
(rendered by `SessionTypeRadioGroup`) to unhide the advanced options before asserting or
clicking them, since those are hidden behind the toggle by default.

### AC3 — `OmnibarPage` page-object helper extracted
A new `tests/e2e/pages/OmnibarPage.ts` page helper encapsulates:
- `open()` — Ctrl+Shift+K + wait for radiogroup
- `selectSessionType(label)` — expands advanced section if needed, clicks the radio
- Current `data-testid` and aria-label constants

All 10 spec files import this helper instead of duplicating `openInCreationMode()` and
radio-click logic.

### AC4 — Omnibar-open anchor updated in `alias.spec.ts` and `omnibar-backlog-intent-confirm.spec.ts`
Replace `page.getByText("New Session").click()` with the keyboard shortcut `Ctrl+Shift+K`
(same as the other spec files), or with `page.getByTestId('new-session-button')` if a
stable `data-testid` is added to the button.

### AC5 — Mobile readiness anchor fixed in `touch-targets.spec.ts` and `session-creation-async.spec.ts`
Replace `waitForSelector('[aria-label="Search sessions"]')` with a selector that is
guaranteed to be present on the default mobile route (e.g. `'nav'`, `'[data-testid="bottom-nav"]'`,
or a Playwright `waitForLoadState('networkidle')` + a stable post-hydration element).

### AC6 — All 90 baseline rows pass or are removed
After the spec rewrites, running `cd tests/e2e && bun run test` against the Bun build in
test mode produces 0 failures for the 10 affected spec files, and the
`tests/e2e/baseline/next-e2e-baseline.json` diff removes (or converts to `pass`) all 90
previously-failing rows.

### AC7 — No new test-only `data-testid` attributes added to production components without justification
Prefer existing stable selectors (`aria-label`, `role`+`name`, keyboard shortcut) over
adding new `data-testid` values to production UI components unless a stable semantic
anchor genuinely does not exist.

---

## Out of Scope

- Fixing any other baseline-fail rows outside the 10 spec files listed above
- Changing the omnibar UI itself (labels, layout, keyboard shortcuts)
- Adding new E2E coverage for session creation beyond what the existing specs already test
- Updating `next-e2e-baseline.json` rows for specs not in this item's list

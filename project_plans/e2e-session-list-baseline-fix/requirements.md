# Requirements: e2e: 48 baseline-fail rows cannot find seeded session cards / list controls

**Item ID:** 98383e8b-2027-44fd-8144-137ff57a2b31  
**Category:** bugfix  
**Priority:** P2 — 48 baseline rows blocked; directly inflates the Next-baseline fail count
  and prevents meaningful signal from the CI baseline diff.

---

## Background

After PR #1166, `tests/e2e/baseline/baseline-fail-triage.json` catalogues 529 baseline
fail rows of class `session-list-fixtures-or-ui-drift` (48 of those rows) where:

1. `expect(locator).toBeVisible()` on
   `[data-testid="session-card"], [data-testid="session-row"]` filtered by seeded
   session text (`/tmp/e2e-idle-chip`, `payment-stripe-integration`, …) times out.
2. `page.getByLabel("Group sessions by")` or
   `page.locator('select[aria-label="Group sessions by"]')` finds zero elements (selector
   drift: the actual `aria-label` in `SessionList.tsx` is
   `"Group sessions by (keyboard: G)"`).
3. `getByRole(…, { name: "Session actions" })` / related locators hit an ambiguity error
   because every visible `SessionRow` renders an `aria-label="Session actions"` group,
   producing 15+ matches when the full session list is visible.

The failing specs (16 files, 48 baseline rows):

```
browser-passthrough.spec.ts (4)       create-pull-request.spec.ts (6)
demo.spec.ts (2)                       hidden-session-quiet.spec.ts (2)
idle-session-chip.spec.ts (2)          mobile-navigation.spec.ts (2)
review-queue-priority-tiers.spec.ts (2) session-actions-steer-focus.spec.ts (2)
session-artifacts.spec.ts (2)          session-board-view.spec.ts (2)
session-list-collapse-groups.spec.ts (4) session-list-density.spec.ts (2)
session-pin.spec.ts (4)                session-program-change.spec.ts (4)
shell-tabs.spec.ts (4)                 smoke.spec.ts (4)
```

---

## Root-Cause Hypotheses (pre-investigation)

Two non-exclusive hypotheses from the item description:

**H1 — Seeded sessions not surfaced.** The `seed-demo` binary writes
`<testDir>/sessions.db` before the server starts; if the server ignores that
pre-seeded DB (re-initialises to empty, or the config-dir path resolution produces a
different path), no seeded sessions appear and all filtered locators time out.

**H2 — List UI / selector drift.**
  - `browser-passthrough.spec.ts` and others search only for
    `[data-testid="session-card"]`, but `session-card` is rendered only in Board view
    (`SessionBoard` / `SessionCard.tsx`); the default view is List, which renders
    `[data-testid="session-row"]` (`SessionList` / `SessionRow.tsx`).
  - `aria-label="Group sessions by"` (exact CSS attribute match in `demo.spec.ts`,
    `SessionsPage.ts`, `clips.ts`) no longer matches `SessionList.tsx`'s current label
    `"Group sessions by (keyboard: G)"`.
  - `Session actions` ambiguity: `SessionRow.tsx` renders one `aria-label="Session actions"`
    group per row; with many sessions visible a strict `getByRole` call finds 15+ matches.

---

## Acceptance Criteria

| # | Criterion | Test |
|---|-----------|------|
| AC-0 | Running the 16 failing spec files against a local test-mode server produces zero failures attributable to "session-card/session-row not found" for seeded sessions | Manual Playwright run |
| AC-1 | Root cause for each of the 48 rows is documented (H1, H2-selector-card, H2-label, H2-ambiguity, or other) | `research.md` findings |
| AC-2 | `browser-passthrough.spec.ts`: session created via API is located in list view (using `session-row` or combined selector) | spec passes locally |
| AC-3 | `demo.spec.ts` and `SessionsPage.ts` groupBy selectors are updated to match the actual `aria-label` or use a view-mode-aware locator | spec passes locally |
| AC-4 | `session-list-collapse-groups.spec.ts` groupBy `getByLabel` locator resolves without strict-mode error | spec passes locally |
| AC-5 | "Session actions" locator usages in affected specs are scoped to avoid ambiguity (e.g. scoped within a specific row, or use `first()` where intentional) | spec passes locally |
| AC-6 | Seeded-session visibility is confirmed: seed binary writes to the same DB path the server reads; or a confirmed mismatch is documented as the fix path | `research.md` |
| AC-7 | `baseline-fail-triage.json` updated to remove the `session-list-fixtures-or-ui-drift` rows that are fixed | File updated |
| AC-8 | No new test-smell anti-patterns introduced (no `waitForTimeout`, locators use `data-testid` or ARIA roles per `e2e-test-conventions` skill) | Code review |

---

## Out of Scope

- Fixing the other 481 baseline rows (separate items).
- Changing the `SessionList.tsx` aria-label back to remove the keyboard hint — the label
  is intentional UX; specs must adapt to it.
- Adding Board-mode as the new default — the default is "list"; tests must not rely on
  "board" being the default.

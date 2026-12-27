# Pre-mortem: fix-e2e-omnibar-labels
**Date**: 2026-11-04

## Failure Modes

| # | Failure | First Symptom | Prevention | Severity |
|---|---------|--------------|------------|----------|
| 1 | Baseline JSON surgical edit removes wrong snapshot IDs, masking real UI regressions | Post-merge CI passes on a PR that visually breaks the omnibar; a later bisect finds the culprit commit was this chore | Cross-reference every removed ID against its failing test name in a side-by-side diff; keep a "removed-IDs.txt" scratch list and confirm each one maps to a known failing test before committing | P1 |
| 2 | `OmnibarPage.openFromUrl` readiness anchor still races after union selector fix | Intermittent `TimeoutError` / `ElementNotFound` on omnibar interaction lines in CI; passes locally and on retry | Add an explicit `expect(locator).toBeVisible()` for a stable `data-testid` element that only renders after the omnibar is fully mounted; treat union-selector as a migration aid, not a timing guarantee | P1 |
| 3 | `addInitScript` for onboarding dismissal placed after `page.goto` in one or more updated spec files | Tests fail with "element is obscured" or "click intercepted" errors on the main UI; the onboarding modal is covering the target | Audit every spec file's `beforeEach`/setup block to confirm `addInitScript` appears before the first `goto`; add a grep gate (`grep -n "addInitScript\|page.goto"`) to verify order | P1 |
| 4 | `one-off-session.spec.ts` radio label regex (`/one.off/i`) not updated to match "Temporary (no git)" | That spec file still reports failures after the chore closes; `getByRole`/`getByLabel` returns no match, throwing `StrictModeViolation` or timeout | Grep for `/one.off/i` and every old radio-label string before marking the chore done; run the specific test file locally with `npx playwright test one-off-session.spec.ts` | P2 |
| 5 | `nth(1)` → `nth(0)` fix in `session-create-new-project.spec.ts:69` selects the wrong element silently | Test passes (no assertion error) but subsequent actions interact with the wrong session; a later functional test reveals the silent wrong-behavior pass | After applying the index change, add an assertion on the element's visible text (`expect(el).toContainText("…")`) immediately after selection; run the test with `--headed` to visually confirm the targeted element | P2 |

## P1 Items (address before implementation)

- [ ] Baseline JSON surgical edit — build a named mapping of removed IDs to failing test names; have a second reviewer spot-check at least five removed IDs against CI failure logs before merging
- [ ] openFromUrl race — replace the union-selector readiness check with an `expect(page.getByTestId('omnibar-ready-sentinel')).toBeVisible()` or equivalent stable anchor; do not rely on the union selector alone for timing
- [ ] addInitScript ordering — add a pre-commit grep assertion (`grep -n "addInitScript\|page.goto"` across all modified spec files) confirming `addInitScript` lines precede every `goto` call in the same file; treat any inversion as a blocking defect

## P3 Items (address if time permits)

- [ ] `NEW_PROJECT_OPEN_AS` sub-selector labels ("New Worktree", "Directory") — confirm these exact strings appear in the updated spec assertions; a stray rename here produces a silent wrong-selector match, not a test failure

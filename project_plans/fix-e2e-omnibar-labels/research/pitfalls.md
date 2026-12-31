# Pitfalls for E2E Omnibar Label Fix

## 1. Race condition: Ctrl+Shift+K without a readiness anchor

`session-create-new-worktree.spec.ts` and `session-create-existing-worktree.spec.ts` both fire
`Control+Shift+K` immediately after `waitUntil: 'domcontentloaded'` with **no readiness anchor**
(see `openInCreationMode` in each file). The OmnibarContext keyboard listener is registered in a
React `useEffect`, which runs after hydration — `domcontentloaded` fires before React has mounted.

`session-creation-async.spec.ts` uses `input[aria-label="Search sessions"]` as its anchor
(lines 17, 171, 234, 249). That input lives in `SessionBoard.tsx` (line 941) and
`SessionList.tsx` (line 1006) — both are desktop-only panels. On mobile viewports neither
element is rendered, so using it as a mobile readiness anchor is unsafe.

**Safe anchor**: wait for `page.getByRole('radiogroup', { name: 'Session type' })` to be visible
*after* the keypress (with a generous timeout), which is what the new-worktree and
existing-worktree specs already do after the press. That implicitly retries the keypress if the
listener wasn't ready. Alternatively, use the `data-testid="omnibar-create-session-button"`
region that the panel renders, or any stable element from the main layout that proves React has
mounted (e.g. the main nav landmark). Do not add a bare `waitForTimeout`.

## 2. Advanced section must be expanded — no leakage between tests, but no auto-open either

`existing_worktree` ("Existing branch") and `new_project` ("New Project") are both in
`ADVANCED_TYPES` (`OmnibarCreationPanel.tsx` line 79):

```
const ADVANCED_TYPES = [SESSION_TYPES[2], SESSION_TYPES[4]]; // existing_worktree, new_project
```

The collapse button renders `"▾ More"` / `"▴ Less"` (line 140). `advancedOpen` initialises from
`ADVANCED_VALUES.has(value)` (line 119), which is false when the omnibar opens fresh to its
default `new_worktree` selection — so the section is **closed by default**.

Every call to `openInCreationMode` navigates fresh (`page.goto`) and reopens the omnibar via
Ctrl+Shift+K, resetting React state. There is **no leakage** of expanded state between tests:
each test gets a fresh page (Playwright's default per-test context) and the section resets.

However, every test that clicks `"Existing branch"` or `"New Project"` **must first expand
the section**, e.g.:

```ts
await page.getByRole('button', { name: /More/ }).click();
// or scope to the collapsible header by aria-expanded attribute:
await page.locator('[aria-expanded="false"]', { hasText: 'More' }).click();
```

This is currently missing from all tests in `session-create-existing-worktree.spec.ts` and
`session-create-new-project.spec.ts`. The click will silently fail (element not found) or hit
an invisible radio, causing cascading assertion failures downstream.

## 3. Locator ambiguity for "Directory" / "New Worktree" in New Project sub-selector

There are **two separate radio groups** that share option labels:

| Context | Value | Current UI label |
|---|---|---|
| Main session-type group (top-level) | `directory` | "Existing folder" ← RENAMED |
| NEW_PROJECT_OPEN_AS sub-group | `directory` | "Directory" ← unchanged |
| Main session-type group (top-level) | `new_worktree` | "New branch (isolated)" ← RENAMED |
| NEW_PROJECT_OPEN_AS sub-group | `new_worktree` | "New Worktree" ← unchanged |

`session-create-new-project.spec.ts` already uses `.last()` for the sub-group "Directory" (lines 81, 96),
which works as long as "Existing folder" replaces the top-level "Directory". That assumption holds
with the new labels.

For the sub-group "New Worktree", line 69 uses `.nth(1)`:

```ts
const newWorktreeOption = page.getByRole('radio', { name: 'New Worktree' }).nth(1);
```

This assumed `.nth(0)` = top-level "New Worktree" (now renamed), `.nth(1)` = sub-option. After the
rename, only the sub-option remains, so `.nth(1)` will **fail** (only one element matches). Fix:
use `.nth(0)` or scope the locator to the sub-group container to avoid index coupling.

`session-create-existing-worktree.spec.ts` uses `'Use Worktree'` throughout (e.g. line 21) — this
label does not exist in the current UI. The correct label is `"Existing branch"`.

`session-create-new-worktree.spec.ts` line 22 uses `'New Worktree'` for the top-level radio — the
correct label is `"New branch (isolated)"`.

## 4. Baseline file: surgical edits only — no regeneration from scratch

`tests/e2e/baseline/next-e2e-baseline.json` is consumed by `scripts/e2e-baseline-compare.ts` as
a read-only reference; the script has no `--update` flag. The file is committed manually. CI
(`.github/workflows/build.yml` lines 634, 699) passes `--baseline next-e2e-baseline.json` to
compare Bun run results against it.

Risk: if you delete more rows than the 90 failing ones (e.g. by overwriting the file from a
partial test run), you create false negatives — the gate sees those tests as "not baselined" and
could pass them silently even when they're broken. Conversely, leaving stale passing entries for
tests whose IDs changed (from label changes) causes permanent gate failures.

Safe approach: edit the file surgically — remove only the specific test IDs for the 90 failing
tests, verify by running `bun run scripts/e2e-baseline-compare.ts --baseline ... --bun-reports ...`
locally before committing. Do not regenerate from scratch unless you have a full clean Bun run.

## 5. Partial update state across spec files

`launcher-presets.spec.ts` already uses `'Temporary (no git)'` (new label for `one_off`, line 62)
— partially updated. Other specs still have stale labels:

| Spec file | Stale label used | Correct current label |
|---|---|---|
| `session-create-new-worktree.spec.ts:22` | `'New Worktree'` | `'New branch (isolated)'` |
| `session-create-existing-worktree.spec.ts` (all tests) | `'Use Worktree'` | `'Existing branch'` |
| `session-create-new-project.spec.ts:69` | `'New Worktree'` with `.nth(1)` | `'New Worktree'` with `.nth(0)` (sub-option unchanged) |

`session-create-new-project.spec.ts` radio for the main "New Project" type still matches — that
label was not renamed — but those tests require the "More" expand click first (see pitfall 2).

## 6. Test isolation: addInitScript does not cross test boundaries

Each Playwright test with `async ({ page })` runs in its own browser context (Playwright's default);
`page.addInitScript` only applies to that page's subsequent navigations. It does not bleed into
other tests or specs sharing the same test server.

`a11y-responsiveness-states.spec.ts` uses `context.addInitScript` (line 28), which covers all
pages in that context — but since the context is per-test, it's still isolated.

The pattern documented in `accessibility.spec.ts` (line 321) — where a `beforeEach`-registered
`addInitScript` is re-registered inside a parameterised loop because the page is reused across
iterations — only applies when a test file explicitly shares a single page across multiple `test()`
calls via `test.beforeAll`. None of the omnibar creation specs do this. No cross-spec isolation
issue from `addInitScript`.

One real concern: specs that do NOT call `addInitScript` to dismiss onboarding before `page.goto`
may see the onboarding modal obscure the omnibar. If the test server starts fresh without
pre-seeded `stapler-squad:onboarded=true` in localStorage, the modal appears on first load and
the `Control+Shift+K` shortcut may be intercepted or the omnibar blocked. Add
`page.addInitScript(() => localStorage.setItem('stapler-squad:onboarded', 'true'))` **before**
the `page.goto` in `openInCreationMode` to prevent this.

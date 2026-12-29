# Implementation Plan: fix-e2e-omnibar-labels

**Feature**: Update E2E test locators and extract OmnibarPage helper after PR #1166 redesign
**Date**: 2026-11-04
**Status**: Ready for implementation
**ADRs**: None

---

## Creative Pass — Approaches Considered

| Approach | Strength | Weakness |
|---|---|---|
| **A — OmnibarPage POM + surgical spec edits** (chosen) | Matches the existing 37-file page-helper pattern; deduplicates `openInCreationMode` across 6 files; single helper owns the "More" expand logic so future label changes are a one-line fix | Requires touching all 10 spec files, so the diff is wide; baseline JSON also needs editing |
| **B — Inline fix only, no new helper** | Narrowest diff; zero risk of a new abstraction being wrong | `openInCreationMode` stays duplicated in 6 files; "More" expand logic must be written in every spec that needs an advanced type; next label change breaks just as many files |
| **C — data-testid on each radio button** | Selector is label-independent forever | Adds production attributes purely for tests (violates AC7); still needs the `OmnibarPage` helper to be useful; more invasive than the problem warrants |

**Chosen: Approach A.** Label-based locators via `getByRole('radio', { name })` are the idiomatic Playwright choice for ARIA-rich components. The POM centralises the unstable surface; Approach B leaves the problem intact.

---

## Domain Glossary

| Term | Definition |
|---|---|
| **OmnibarPage** | The new Playwright Page Object Model class (`tests/e2e/pages/OmnibarPage.ts`) that encapsulates omnibar open/select/submit actions |
| **primary type** | A session-creation radio that is always visible without expanding the "More" section: `new_worktree`, `directory`, `one_off` |
| **advanced type** | A session-creation radio hidden behind the "More" toggle until expanded: `existing_worktree`, `new_project` |
| **openInCreationMode** | Shorthand for the pattern: navigate to home, dismiss onboarding, press Ctrl+Shift+K, wait for the radiogroup — duplicated verbatim in 6 spec files today |
| **readiness anchor** | A DOM element whose appearance proves the SPA has hydrated enough to receive a keyboard shortcut; replaces the fragile `input[aria-label="Search sessions"]` selector |

---

## Pattern Decisions

| Decision | Choice | Rationale |
|---|---|---|
| Page Object pattern | Plain TS class, `constructor(page: Page)` | Matches existing 37-file convention in `tests/e2e/pages/` |
| Advanced-type expand | `page.getByRole('button', { name: /More/i })` scoped inside the radiogroup | No `data-testid` exists; role + name is stable per ARIA |
| Readiness anchor replacement | `'input[aria-label="Search sessions"], [aria-label="Create new session"]'` (union selector) | Desktop: search input is visible; mobile: BottomNav "Create new session" button is visible (BottomNav.tsx line 215). Both render post-hydration on the home route; covers all viewports without relying on `display: none`-hidden elements |
| Onboarding dismissal | `page.addInitScript(() => localStorage.setItem('stapler-squad:onboarded', 'true'))` before `page.goto` | Established pattern across ci-status-badge, session-completion-summary, session-creation-async specs |
| Baseline edit strategy | Surgical removal of 90 specific test IDs | Overwriting from a partial run risks hiding still-failing tests |
| `openInCreationMode` consolidation scope | Extracted to `OmnibarPage.openFromUrl(url)` | Keeps navigation in a named method; reduces duplication from 6 inline copies to 0 |
| **Rejected — Approach B** | Inline-only fix | Leaves duplication and "More" logic scattered; next label change breaks the same 10 files |
| **Rejected — Approach C** | Add `data-testid` to radios | Violates AC7; label-based selectors are correct for ARIA radio buttons |

---

## Tech Debt Disposition

None identified. This is a test-only change; no production code or schema is modified.

---

## Observability Plan

None required for a test-maintenance chore. CI pass/fail on the 10 affected spec files is the signal.

---

## Risk Control

| Risk | Mitigation |
|---|---|
| `openFromUrl` race (Ctrl+Shift+K fires before listener attached) | `addInitScript` + wait for `'input[aria-label="Search sessions"], [aria-label="Create new session"]'` before pressing shortcut — union selector resolves at desktop (search input) and mobile (BottomNav "Create new session" button); avoids `[aria-label="Bottom navigation"]` which is `display:none` at desktop viewports (min-width: 900px) and would timeout |
| "More" expand already open on second test in a describe block | Each test gets a fresh page context (Playwright default); no cross-test state |
| `nth(1)` → `nth(0)` fix in new-project spec breaks if 2 radios really exist | Re-read source: after rename, only 1 `New Worktree` radio in the main group; the sub-group "Open as" uses different labels ("New Worktree" / "Directory") — the fix is correct |
| Baseline JSON edit corrupts file | Edit surgically with `JSON.parse` / `JSON.stringify` round-trip, not text replacement; validate with `jq` after |
| `alias.spec.ts` and `omnibar-backlog-intent-confirm.spec.ts` lose readiness wait when removing `waitForSelector('input[aria-label="Search sessions"]')` | `OmnibarPage.openFromUrl` provides the new readiness anchor explicitly |
| **P1-Pre-mortem** Baseline JSON: wrong snapshot IDs removed masks real regressions | Cross-reference each removed test ID against the spec file's `test.describe`/`test()` names before deleting; a second reviewer must spot-check 5 random entries in the diff before merging (Task 2.1.1a) |
| **P1-Pre-mortem** `addInitScript` called after `page.goto` (developer error) | The `openFromUrl` implementation in Task 1.1.1a shows `addInitScript` before `goto` — code review must verify this order; add a code comment warning not to reorder |
| **P1-Pre-mortem** `one-off-session.spec.ts` label regex `/one.off/i` doesn't match "Temporary (no git)" | Task 1.4.3a explicitly replaces the regex with the exact string — validation check AC1b confirms no `/one.off/i` pattern remains |

---

## Unresolved Questions

None — research findings provide sufficient detail to implement without ambiguity.

---

## Dependency Visualization

```
Story 1 (OmnibarPage helper)
  └── Story 2 (session-create-* specs) — imports OmnibarPage
  └── Story 3 (alias + backlog-intent) — imports OmnibarPage
  └── Story 4 (touch-targets + session-creation-async) — uses readiness anchor from OmnibarPage
  └── Story 5 (launcher-presets testid fix) — independent, no OmnibarPage dependency
Story 2–5 all complete
  └── Story 6 (baseline JSON update) — only after all specs pass
```

---

## Phase 1: Test Infrastructure and Locator Fixes

### Epic 1.1: OmnibarPage Helper

**Goal**: Create `tests/e2e/pages/OmnibarPage.ts` as the single authoritative helper for opening and interacting with the omnibar creation panel, eliminating the 6-way duplication of `openInCreationMode`.

#### Story 1.1.1: Implement OmnibarPage class

**As a** test author, **I want** a page-object helper that opens the omnibar and selects a session type, **so that** each spec file can use a single import instead of duplicating navigation + keyboard + wait logic.

**Acceptance Criteria**:
- `OmnibarPage.openFromUrl(url)` navigates, dismisses onboarding, presses Ctrl+Shift+K, and waits for the radiogroup; all 6 callers that previously had an inline `openInCreationMode` can call this instead.
  - *Given* a fresh page context, *When* `openFromUrl(BASE_URL)` is called, *Then* the radiogroup with accessible name "Session Type" is visible.
- `OmnibarPage.selectSessionType(label)` clicks the named radio; if the radio is an advanced type, it first expands the "More" section.
  - *Given* the omnibar is open, *When* `selectSessionType('Existing branch')` is called, *Then* the "More" toggle is clicked first, then the "Existing branch" radio is clicked and reads `aria-checked="true"`.
- `OmnibarPage.submitButton` returns `page.getByTestId('omnibar-create-session-button')`.
- `SESSION_TYPE_LABELS` constant map exported for use in specs that need to reference a label by value key.
- `ADVANCED_TYPES` set exported; contains `'existing_worktree'` and `'new_project'`.

**Files**: `tests/e2e/pages/OmnibarPage.ts`

##### Task 1.1.1a: Write OmnibarPage.ts

Exact implementation requirements:

```typescript
// tests/e2e/pages/OmnibarPage.ts
import { Page, Locator, expect } from '@playwright/test';

export const SESSION_TYPE_LABELS = {
  new_worktree: 'New branch (isolated)',
  directory: 'Existing folder',
  existing_worktree: 'Existing branch',
  one_off: 'Temporary (no git)',
  new_project: 'New Project',
} as const;

export type SessionType = keyof typeof SESSION_TYPE_LABELS;

export const ADVANCED_TYPES = new Set<SessionType>(['existing_worktree', 'new_project']);

export class OmnibarPage {
  readonly page: Page;
  readonly radioGroup: Locator;
  readonly submitButton: Locator;

  constructor(page: Page) {
    this.page = page;
    this.radioGroup = page.getByRole('radiogroup', { name: /Session [Tt]ype/ });
    this.submitButton = page.getByTestId('omnibar-create-session-button');
  }

  /**
   * Navigates to url, dismisses onboarding (via initScript), presses
   * Ctrl+Shift+K, and waits for the omnibar creation panel's radiogroup.
   * addInitScript must be called before goto — call this method first in
   * beforeEach or the start of a test, before any other page interaction.
   */
  async openFromUrl(url: string): Promise<void> {
    await this.page.addInitScript(() => {
      try {
        window.localStorage.setItem('stapler-squad:onboarded', 'true');
      } catch { /* ignore */ }
    });
    await this.page.goto(url, { waitUntil: 'domcontentloaded', timeout: 10000 });
    // Union selector covers both viewports: search input is visible at desktop (≥900 px);
    // BottomNav "Create new session" button is visible at mobile (<900 px, BottomNav.tsx line 215).
    // Using [aria-label="Bottom navigation"] alone would timeout at desktop because
    // BottomNav is hidden via display:none at min-width:900px.
    await this.page.waitForSelector('input[aria-label="Search sessions"], [aria-label="Create new session"]', { timeout: 15000 });
    await this.page.keyboard.press('Control+Shift+K');
    await expect(this.radioGroup).toBeVisible({ timeout: 5000 });
  }

  /**
   * Selects a session type by its current UI label. Automatically expands
   * the "More" section for advanced types before clicking.
   */
  async selectSessionType(type: SessionType): Promise<void> {
    if (ADVANCED_TYPES.has(type)) {
      const moreButton = this.radioGroup.getByRole('button', { name: /More/i });
      const expanded = await moreButton.getAttribute('aria-expanded');
      if (expanded !== 'true') {
        await moreButton.click();
      }
    }
    await this.page.getByRole('radio', { name: SESSION_TYPE_LABELS[type] }).click();
  }
}
```

- Files: `tests/e2e/pages/OmnibarPage.ts`
- Cost class: XS

---

### Epic 1.2: Fix Radio Locators in session-create-* Specs

**Goal**: Replace all stale radio-button label strings in the four session-create-* spec files and add "More" expand steps where needed.

#### Story 1.2.1: Fix session-create-new-worktree.spec.ts

**As a** CI pipeline, **I want** the new-worktree spec to target the current label, **so that** its 4 baseline rows pass.

**Acceptance Criteria**:
- All `getByRole('radio', { name: 'New Worktree' })` calls replaced with `getByRole('radio', { name: 'New branch (isolated)' })`.
- The local `openInCreationMode` function deleted; replaced with `OmnibarPage.openFromUrl`.
  - *Given* the spec runs, *When* each test opens the omnibar, *Then* no timeout on the radio locator.

**Files**: `tests/e2e/session-create-new-worktree.spec.ts`

##### Task 1.2.1a: Update new-worktree spec

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- Delete the local `openInCreationMode` function.
- Replace every call to `openInCreationMode(page)` with `await new OmnibarPage(page).openFromUrl(BASE_URL)`.
- Replace every occurrence of `'New Worktree'` (as a radio name) with `'New branch (isolated)'`.
- Note: The radiogroup name in this file is `'Session type'` (lowercase t) — `OmnibarPage.radioGroup` uses a case-insensitive regex `/Session [Tt]ype/` so this is fine.
- Files: `tests/e2e/session-create-new-worktree.spec.ts`
- Cost class: XS

#### Story 1.2.2: Fix session-create-directory.spec.ts

**As a** CI pipeline, **I want** the directory spec to target the current label, **so that** its 14 baseline rows pass.

**Acceptance Criteria**:
- All `getByRole('radio', { name: 'Directory' })` calls replaced with `getByRole('radio', { name: 'Existing folder' })`.
- Local `openInCreationMode` deleted; `OmnibarPage.openFromUrl` used instead.
  - *Given* the spec runs, *When* "Existing folder" radio is targeted, *Then* no timeout.

**Files**: `tests/e2e/session-create-directory.spec.ts`

##### Task 1.2.2a: Update directory spec

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- Delete local `openInCreationMode` and replace all call sites with `await new OmnibarPage(page).openFromUrl(BASE_URL)`.
- Replace `'Directory'` radio name with `'Existing folder'` at every occurrence (both the click target and the `toHaveAttribute` assertion locator).
- Note: `'Directory'` also appears in the "Open as" sub-group within `session-create-new-project.spec.ts` — do NOT touch that file here; it is handled in Story 1.2.4.
- Files: `tests/e2e/session-create-directory.spec.ts`
- Cost class: XS

#### Story 1.2.3: Fix session-create-existing-worktree.spec.ts

**As a** CI pipeline, **I want** the existing-worktree spec to find the radio after expanding "More", **so that** its 14 baseline rows pass.

**Acceptance Criteria**:
- All `getByRole('radio', { name: 'Use Worktree' })` calls replaced with `getByRole('radio', { name: 'Existing branch' })`.
- Each click on the radio is preceded by an expand of the "More" section (or a call to `OmnibarPage.selectSessionType('existing_worktree')`).
- Local `openInCreationMode` deleted; `OmnibarPage.openFromUrl` used instead.
  - *Given* the spec runs, *When* `selectSessionType('existing_worktree')` is called, *Then* "More" is expanded and the radio is clicked.

**Files**: `tests/e2e/session-create-existing-worktree.spec.ts`

##### Task 1.2.3a: Update existing-worktree spec

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- Delete local `openInCreationMode` and replace all call sites.
- Each test: replace `await page.getByRole('radio', { name: 'Use Worktree' }).click()` with:
  ```typescript
  const omnibar = new OmnibarPage(page);
  // openFromUrl already called above; just select the type:
  await omnibar.selectSessionType('existing_worktree');
  ```
  Or, where the OmnibarPage instance is available from the openFromUrl call, reuse it.
- Replace all remaining `'Use Worktree'` strings (including assertions) with `'Existing branch'`.
- Files: `tests/e2e/session-create-existing-worktree.spec.ts`
- Cost class: XS

#### Story 1.2.4: Fix session-create-new-project.spec.ts

**As a** CI pipeline, **I want** the new-project spec to expand "More" before targeting the radio, **so that** its 22 baseline rows pass.

**Acceptance Criteria**:
- Every test that clicks "New Project" first calls `omnibar.selectSessionType('new_project')` (which auto-expands "More") instead of clicking the radio directly.
- `T-E2E-NP-005`: the `nth(1)` on `'New Worktree'` changed to `nth(0)` — after the rename to "New branch (isolated)" for the main radio, only the "Open as" sub-group still uses `'New Worktree'`, so there is exactly 1 element; `nth(0)` is the correct index.
- Local `openInCreationMode` deleted; `OmnibarPage.openFromUrl` used instead.
  - *Given* the spec runs, *When* `selectSessionType('new_project')` is called, *Then* "More" expands and "New Project" is selected.
  - *Given* `T-E2E-NP-005` runs, *When* checking the "Open as" default, *Then* `nth(0)` locates the single "New Worktree" radio in the sub-group without timeout.

**Files**: `tests/e2e/session-create-new-project.spec.ts`

##### Task 1.2.4a: Update new-project spec

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- Delete local `openInCreationMode`; create an `OmnibarPage` instance in each test (or in a shared `let omnibar: OmnibarPage` per describe block).
- Replace each `await page.getByRole('radio', { name: 'New Project' }).click()` with `await omnibar.selectSessionType('new_project')`.
- In `T-E2E-NP-005` (line 69): change `page.getByRole('radio', { name: 'New Worktree' }).nth(1)` to `page.getByRole('radio', { name: 'New Worktree' }).nth(0)`.
- The "Open as" sub-selector labels `'New Worktree'` and `'Directory'` (lines 69, 81, 96) are NOT renamed — these are sub-group radios that were not part of the redesign. Keep them as-is.
- Files: `tests/e2e/session-create-new-project.spec.ts`
- Cost class: S

---

### Epic 1.3: Fix Omnibar-Open Anchors

**Goal**: Replace `page.getByText("New Session").click()` with Ctrl+Shift+K in the two specs that use it, eliminating fragile text-button targeting.

#### Story 1.3.1: Fix alias.spec.ts

**As a** CI pipeline, **I want** alias tests to open the omnibar via keyboard shortcut, **so that** its 4 baseline rows pass reliably.

**Acceptance Criteria**:
- `page.getByText("New Session").click()` removed.
- `OmnibarPage.openFromUrl` used instead.
- `waitForSelector('input[aria-label="Search sessions"]')` in `beforeEach` removed; `openFromUrl`'s own wait handles readiness.
  - *Given* the spec runs, *When* `openFromUrl` is called, *Then* the omnibar opens and the alias palette can be tested.

**Files**: `tests/e2e/alias.spec.ts`

##### Task 1.3.1a: Update alias.spec.ts

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- Remove the `beforeEach` `waitForSelector('input[aria-label="Search sessions"]')` call (or convert the `beforeEach` to only do `page.goto`; let each test call `openFromUrl`).
- Replace each `await page.getByText("New Session").click()` with the `OmnibarPage.openFromUrl(BASE_URL)` pattern.
- After `openFromUrl`, the omnibar input is available; find it via `page.locator('[aria-label="Session source input"]')` (consistent with other specs) rather than the multi-selector fallback currently in the file.
- Files: `tests/e2e/alias.spec.ts`
- Cost class: XS

#### Story 1.3.2: Fix omnibar-backlog-intent-confirm.spec.ts

**As a** CI pipeline, **I want** the backlog-intent spec to open the omnibar via keyboard shortcut, **so that** its 2 baseline rows pass.

**Acceptance Criteria**:
- `page.getByText('New Session').first().click()` removed; `OmnibarPage.openFromUrl` used instead.
- Omnibar input located via `page.locator('[aria-label="Session source input"]')`.
  - *Given* the spec runs, *When* `openFromUrl` is called, *Then* the omnibar is open and the `backlog:` prefix test can proceed.

**Files**: `tests/e2e/omnibar-backlog-intent-confirm.spec.ts`

##### Task 1.3.2a: Update omnibar-backlog-intent-confirm.spec.ts

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- In the test body, replace:
  ```typescript
  await page.goto(BASE_URL, { waitUntil: 'domcontentloaded', timeout: 15000 });
  await page.getByText('New Session').first().click();
  const omnibarInput = page.locator('input[aria-label="Search sessions"], input[placeholder*="session"], input[type="text"]').first();
  await expect(omnibarInput).toBeVisible({ timeout: 5000 });
  ```
  with:
  ```typescript
  const omnibar = new OmnibarPage(page);
  await omnibar.openFromUrl(BASE_URL);
  const omnibarInput = page.locator('[aria-label="Session source input"]');
  ```
- Remove the `page.screenshot` calls (they write to a path relative to CWD, which is fragile in CI; they produce no assertion value). If there is a reason to keep them, leave them — but they are not required for any AC.
- Files: `tests/e2e/omnibar-backlog-intent-confirm.spec.ts`
- Cost class: XS

---

### Epic 1.4: Fix Mobile Readiness Anchors and one-off-session.spec.ts

**Goal**: Replace `waitForSelector('[aria-label="Search sessions"]')` with the stable `[aria-label="Bottom navigation"]` anchor, and fix `one-off-session.spec.ts`'s fragile `New Session` button click.

#### Story 1.4.1: Fix touch-targets.spec.ts block 2

**As a** CI pipeline, **I want** the session-detail mobile block to use a stable readiness anchor, **so that** its 18 baseline rows pass at mobile viewport.

**Acceptance Criteria**:
- `page.waitForSelector('[aria-label="Search sessions"]', { timeout: 15000 })` at line 153 replaced with `page.waitForSelector('input[aria-label="Search sessions"], [aria-label="Create new session"]', { timeout: 15000 })`.
  - *Given* the spec runs at a 390×844 mobile viewport, *When* `beforeEach` navigates to `/`, *Then* the wait resolves because `[aria-label="Create new session"]` (the BottomNav "New" button) is visible at mobile viewport.

**Files**: `tests/e2e/touch-targets.spec.ts`

##### Task 1.4.1a: Update touch-targets.spec.ts

- In the `Touch targets — session detail (mobile)` describe block's `beforeEach` (around line 152):
  - Change `await page.waitForSelector('[aria-label="Search sessions"]', { timeout: 15000 })` to `await page.waitForSelector('input[aria-label="Search sessions"], [aria-label="Create new session"]', { timeout: 15000 })`.
- Block 1's `beforeEach` (line 53) already has `'[aria-label="Search sessions"], nav'` — verify it already includes the `nav` fallback; if so, leave it; if not, add the same fallback there too.
- Files: `tests/e2e/touch-targets.spec.ts`
- Cost class: XS

#### Story 1.4.2: Fix session-creation-async.spec.ts readiness anchor

**As a** CI pipeline, **I want** the async-creation spec's `openInCreationMode` to use a stable anchor, **so that** its 2 baseline rows pass.

**Acceptance Criteria**:
- `await page.waitForSelector('input[aria-label="Search sessions"]', { timeout: 15000 })` in `openInCreationMode` replaced with `await page.waitForSelector('input[aria-label="Search sessions"], [aria-label="Create new session"]', { timeout: 15000 })`.
  - *Given* the spec runs at the default desktop viewport (1280×720), *When* `openInCreationMode` is called, *Then* the wait resolves on the search input (visible at desktop). At mobile viewport, it resolves on `[aria-label="Create new session"]` (the BottomNav "New" button).

**Files**: `tests/e2e/session-creation-async.spec.ts`

##### Task 1.4.2a: Update session-creation-async.spec.ts

- In the local `openInCreationMode` function (lines 11–20), replace:
  ```typescript
  await page.waitForSelector('input[aria-label="Search sessions"]', { timeout: 15000 });
  ```
  with:
  ```typescript
  await page.waitForSelector('input[aria-label="Search sessions"], [aria-label="Create new session"]', { timeout: 15000 });
  ```
- Note: this spec already has `addInitScript` in `beforeEach` — the `openInCreationMode` function does not need to add it again. Keep the `beforeEach` pattern intact.
- Files: `tests/e2e/session-creation-async.spec.ts`
- Cost class: XS

#### Story 1.4.3: Fix one-off-session.spec.ts

**As a** CI pipeline, **I want** the one-off spec to open the omnibar via keyboard shortcut, **so that** its 8 baseline rows pass.

**Acceptance Criteria**:
- `page.getByText('New Session').click()` replaced with `OmnibarPage.openFromUrl`.
- Radio locator `page.getByRole('radio', { name: /one.off/i })` can stay as-is (the label "Temporary (no git)" does not match `/one.off/i`), OR updated to `'Temporary (no git)'` for precision. Update to the exact label for consistency with other specs.
  - *Given* the spec runs, *When* `openFromUrl` is called and `selectSessionType('one_off')` is invoked, *Then* the radio is found and selected.

**Files**: `tests/e2e/one-off-session.spec.ts`

##### Task 1.4.3a: Update one-off-session.spec.ts

- Add import: `import { OmnibarPage } from './pages/OmnibarPage';`
- In each test, replace:
  ```typescript
  await page.goto(BASE_URL, { waitUntil: 'domcontentloaded', timeout: 10000 });
  await page.getByText('New Session').click();
  ```
  with the `OmnibarPage.openFromUrl(BASE_URL)` pattern.
- Replace `page.getByRole('radio', { name: /one.off/i })` with `page.getByRole('radio', { name: 'Temporary (no git)' })` for exact matching.
- Note: `one-off-session.spec.ts` has no local `openInCreationMode` — each test navigates inline. The pattern to apply per test is:
  ```typescript
  const omnibar = new OmnibarPage(page);
  await omnibar.openFromUrl(BASE_URL);
  await omnibar.selectSessionType('one_off');
  ```
- Files: `tests/e2e/one-off-session.spec.ts`
- Cost class: XS

---

### Epic 1.5: Fix Stale testid in launcher-presets.spec.ts

**Goal**: Replace the non-existent `omnibar-footer-submit` testid with the real `omnibar-create-session-button`.

#### Story 1.5.1: Fix launcher-presets.spec.ts submit testid

**As a** CI pipeline, **I want** the launcher-presets spec to click the real submit button, **so that** its 2 baseline rows pass.

**Acceptance Criteria**:
- `page.getByTestId("omnibar-footer-submit")` replaced with `page.getByTestId("omnibar-create-session-button")`.
  - *Given* the spec runs, *When* the submit button is clicked, *Then* `waitForURL` resolves to a session URL.

**Files**: `tests/e2e/launcher-presets.spec.ts`

##### Task 1.5.1a: Update launcher-presets testid

- Replace `page.getByTestId("omnibar-footer-submit")` (line 76) with `page.getByTestId("omnibar-create-session-button")`.
- This is the only stale testid in this file; all other selectors are already correct (the spec already uses `'Temporary (no git)'` on line 62 — it was partially updated).
- Files: `tests/e2e/launcher-presets.spec.ts`
- Cost class: XS

---

## Phase 2: Baseline Synchronisation

### Epic 2.1: Update next-e2e-baseline.json

**Goal**: Surgically remove the 90 previously-failing test IDs from `tests/e2e/baseline/next-e2e-baseline.json` so future baseline comparisons are clean.

#### Story 2.1.1: Remove 90 stale baseline rows

**As a** developer, **I want** the baseline JSON to reflect only currently-passing tests, **so that** future regressions are visible rather than masked.

**Acceptance Criteria**:
- All 90 test IDs corresponding to the 10 affected spec files are removed from `next-e2e-baseline.json`.
- The file remains valid JSON after the edit.
- Running `bun run test` on the 10 spec files produces 0 failures, confirming all 90 rows are now passing rather than merely removed.
  - *Given* the baseline JSON is edited and the specs are updated, *When* the 10 spec files run, *Then* 0 failures are reported and the diff against the baseline shows no removed rows.

**Files**: `tests/e2e/baseline/next-e2e-baseline.json`

##### Task 2.1.1a: Identify and remove 90 baseline rows

- Run the 10 affected spec files against the test server to generate the current passing set.
- Parse `next-e2e-baseline.json` as JSON; remove entries whose test-ID prefix matches any of the 10 spec files:
  - `alias.spec.ts`, `launcher-presets.spec.ts`, `omnibar-backlog-intent-confirm.spec.ts`, `one-off-session.spec.ts`, `session-create-directory.spec.ts`, `session-create-existing-worktree.spec.ts`, `session-create-new-project.spec.ts`, `session-create-new-worktree.spec.ts`, `session-creation-async.spec.ts`, `touch-targets.spec.ts`
- Write the updated JSON back; verify with `jq . next-e2e-baseline.json > /dev/null` (exit 0 = valid JSON).
- Confirm row count decreased by exactly 90.
- Files: `tests/e2e/baseline/next-e2e-baseline.json`
- Cost class: S

---

## Summary

| Phase | Epics | Stories | Tasks | Cost Classes |
|---|---|---|---|---|
| Phase 1 | 5 | 11 | 11 | 10 × XS, 1 × S |
| Phase 2 | 1 | 1 | 1 | 1 × S |
| **Total** | **6** | **12** | **12** | 10 × XS, 2 × S |

**New files**: 1 (`tests/e2e/pages/OmnibarPage.ts`)
**Modified files**: 10 spec files + 1 baseline JSON = 11 files
**Production files modified**: 0

---

## Implementation notes (2026-12-26, after rebasing 4,134 commits onto main)

Where the work departed from the plan above, which predates that rebase:

- Onboarding is dismissed globally by `playwright.config.ts`, so `OmnibarPage` adds no init script; readiness is a rendered session row.
- Label renames were only part of the failures. Also changed since: payload enums are strings, one-off sends `sessionType` instead of `oneOff`, a missing path shows an inline card (the dialog is now only a fallback), and a phone shows one cockpit pane at a time with no `session-header`.
- Baseline rows were reclassified from a local run, not removed: 84 `pass`, 2 `skipped` (more-actions button: a cockpit pane renders no header for it). The 39.5 px mobile key was fixed in `TerminalOutput.css.ts`, since CI runs every row of a changed spec.
- Not covered: the inline "create repository" card for a missing path; NP-009 to NP-011 exercise the fallback dialog only.

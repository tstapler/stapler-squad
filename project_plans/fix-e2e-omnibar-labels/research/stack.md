# E2E Omnibar Label Fix — Stack Research

## Playwright version

`@playwright/test": "^1.40.0"` (`tests/e2e/package.json`).

Recommended locator strategies at this version:
- `page.getByRole('radio', { name: '<label>' })` — primary; matches `role="radio"` + accessible name from button text content.
- `page.getByRole('radiogroup', { name: '<label>' })` — matches `role="radiogroup"` + accessible name via `aria-labelledby` text.
- `page.getByTestId('<id>')` — for elements with `data-testid`; already in use for `omnibar-create-session-button`.

## RadioGroup ARIA structure (web-app/src/components/ui/RadioGroup.tsx)

The component emits:
- Outer wrapper `<div role="radiogroup" aria-labelledby="<id>">` — `<id>` points to a `<span>` whose text is `groupLabel`.
- Each option rendered as `<button role="radio" aria-checked={value === option.value} data-testid={option.dataTestId}>`.
- Arrow-key navigation cycles focus AND selection (no Space/Enter step).

Consequence for locators:
- `getByRole('radiogroup', { name: 'Session Type' })` matches because Playwright resolves the accessible name via `aria-labelledby` text content — which is `"Session Type"` (capital T, as in `groupLabel="Session Type"` at OmnibarCreationPanel.tsx:128).
- The failing specs currently use `{ name: 'Session type' }` (lowercase t) — that is a **case-sensitive mismatch** that may or may not matter depending on the Playwright version's accessible-name comparator (Playwright 1.40 defaults to case-insensitive accessible-name matching, so this is likely not the primary break, but should be corrected anyway).
- `getByRole('radio', { name: '<label>' })` matches the button's text content, so label renames break it directly.

## Current SESSION_TYPES labels (OmnibarCreationPanel.tsx lines 36–55)

| value | label (current, post-PR-#1166) | visible by default? |
|---|---|---|
| new_worktree | "New branch (isolated)" | yes |
| directory | "Existing folder" | yes |
| one_off | "Temporary (no git)" | yes |
| existing_worktree | "Existing branch" | no (behind "More" toggle) |
| new_project | "New Project" | no (behind "More" toggle) |

The "More/Less" toggle button (`aria-expanded`) expands `ADVANCED_TYPES` into view.

## openInCreationMode helper pattern across failing specs

Every failing spec defines its own local `openInCreationMode` function — there is no shared page-object abstraction for this. All copies are structurally identical:

```ts
async function openInCreationMode(page: import('@playwright/test').Page) {
  await page.goto(BASE_URL, { waitUntil: 'domcontentloaded', timeout: 10000 });
  await page.keyboard.press('Control+Shift+K');
  await expect(page.getByRole('radiogroup', { name: 'Session type' })).toBeVisible({ timeout: 5000 });
}
```

Files confirmed to have this pattern:
- `tests/e2e/session-create-new-worktree.spec.ts` (line 12)
- `tests/e2e/session-create-directory.spec.ts` (line 8)
- `tests/e2e/session-create-existing-worktree.spec.ts` (line 12)
- `tests/e2e/session-create-new-project.spec.ts` (line 11)

The `SessionsPage.ts` page helper uses `getByRole('radio', { name: /temporary \(no git\)/i })` — a regex pattern — which is resilient to minor label changes. The failing specs use exact strings, which is why they broke.

## SessionsPage.ts existing locator conventions

- Uses `page.getByRole('button', { name: /new session/i })` with a regex — good pattern.
- Uses `page.locator('input[aria-label="Search sessions"]')` — the CSS attribute selector the requirements note as fragile.
- Uses `page.getByTestId('omnibar-create-session-button')` for the submit button — stable pattern to follow.

## Changes needed in each failing spec

For each spec file:
1. `openInCreationMode`: change `{ name: 'Session type' }` to `{ name: 'Session Type' }` (or use regex `{ name: /session type/i }`) — matches actual `groupLabel="Session Type"`.
2. Radio label assertions: replace old names with new names per the table above, e.g.:
   - `'New Worktree'` → `'New branch (isolated)'`
   - `'Directory'` → `'Existing folder'`
   - `'Use Worktree'` / `'Existing branch'` → `'Existing branch'` (but must first click "More" to expose the advanced section)
   - `'New Project'` — still `'New Project'` but now also behind "More" toggle
3. Any test selecting an advanced type must first trigger the "More" toggle: `await page.getByRole('button', { name: /more/i }).click()` (the button has `aria-expanded` attribute and text "▾ More"/"▴ Less").
4. `getByText("New Session")` anchors — replace with `getByRole('button', { name: /new session/i })`.
5. `waitForSelector('[aria-label="Search sessions"]')` — replace with `page.getByRole('searchbox', { name: /search sessions/i })` or `page.locator('[data-testid="session-search"]')` if a testid exists.

## Also in scope: NEW_PROJECT_OPEN_AS sub-selector (OmnibarCreationPanel.tsx lines 107-110)

Inside New Project mode there is a secondary RadioGroup with:
- `{ value: "new_worktree", label: "New Worktree" }` — still the old label
- `{ value: "directory", label: "Directory" }` — still the old label

This sub-selector was NOT renamed in PR #1166; it only appears when `new_project` mode is active. Specs that test the New Project "Open as" sub-selector must keep using `'New Worktree'` and `'Directory'` for that particular group, not the top-level session-type labels.

# E2E Omnibar Label Fix — Feature Research

Source: `OmnibarCreationPanel.tsx`, `touch-targets.spec.ts`, `session-creation-async.spec.ts`, `BottomNav.tsx`

---

## 1. Session type visibility split

`OmnibarCreationPanel.tsx` lines 78–79:

```ts
const PRIMARY_TYPES = SESSION_TYPES.slice(0, 2).concat([SESSION_TYPES[3]]); // new_worktree, directory, one_off
const ADVANCED_TYPES = [SESSION_TYPES[2], SESSION_TYPES[4]]; // existing_worktree, new_project
```

| Value | Label (post-PR #1166) | Visible by default |
|---|---|---|
| `new_worktree` | "New branch (isolated)" | Yes |
| `directory` | "Existing folder" | Yes |
| `one_off` | "Temporary (no git)" | Yes |
| `existing_worktree` | "Existing branch" | **No — behind "More"** |
| `new_project` | "New Project" | **No — behind "More"** |

The old labels (before PR #1166) were different names; specs using the old radio-button text will not find the options.

## 2. "More" toggle — no data-testid

The toggle button (`OmnibarCreationPanel.tsx` lines 132–141) has **no `data-testid`**:

```tsx
<button
  type="button"
  tabIndex={-1}
  aria-expanded={advancedOpen}
  onClick={() => setAdvancedOpen((o) => !o)}
  className={styles.radioBtn}
  style={{ opacity: 0.65, fontSize: "0.75em" }}
>
  {advancedOpen ? "▴ Less" : "▾ More"}
</button>
```

The only stable selectors available:
- `button[aria-expanded="false"]` within the `[aria-labelledby="omnibar-session-type-label"]` radiogroup (before expanding)
- `page.getByRole('button', { name: /▾ More/ })` — fragile due to the Unicode arrow; prefer `aria-expanded`
- `page.locator('[aria-expanded="false"]')` scoped to the radiogroup container

The toggle auto-expands when the current form value is an advanced type (`ADVANCED_VALUES.has(value)` check at line 119), so a test selecting `existing_worktree` or `new_project` that pre-sets the value via API may already find the section open.

## 3. `omnibar-footer-submit` testid — does not exist in source

Searching all of `web-app/src/` finds **no `data-testid="omnibar-footer-submit"`**. The actual submit button testid in `OmnibarCreationPanel.tsx` (line 1065) is:

```tsx
data-testid="omnibar-create-session-button"
```

`launcher-presets.spec.ts` line 76 uses `page.getByTestId("omnibar-footer-submit")` — this is a stale/incorrect testid that will fail. It must be updated to `omnibar-create-session-button`. The fix is consistent with what other specs would use once they move to `OmnibarPage.ts`.

## 4. Mobile readiness anchor in `touch-targets.spec.ts`

The first mobile describe block (`line 54`) uses:

```ts
await page.waitForSelector('[aria-label="Search sessions"], nav', { timeout: 15000 });
```

`nav` here is `BottomNav`'s `<nav aria-label="Bottom navigation">` (`BottomNav.tsx` line 184). At mobile viewport, `BottomNav` renders unconditionally on the home route, so `nav` is always present and is a reliable readiness gate even when no sessions exist and the search bar may be absent or zero-height.

The second mobile describe block (`line 153`) drops the `nav` fallback:

```ts
await page.waitForSelector('[aria-label="Search sessions"]', { timeout: 15000 });
```

If the search input is conditionally rendered or its `aria-label` changes, this will time out. The safer form is the CSS selector union used in block 1, or `[aria-label="Bottom navigation"]` as a standalone post-hydration anchor.

## 5. `session-creation-async.spec.ts` readiness anchor

`openInCreationMode` at line 17:

```ts
await page.waitForSelector('input[aria-label="Search sessions"]', { timeout: 15000 });
```

This waits for the search input specifically. A more mobile-safe and framework-agnostic alternative (since `BottomNav` is always rendered post-hydration on the home route):

- `[aria-label="Bottom navigation"]` — always present on home route at any viewport
- `[data-testid="nav-alerts"]` — the Notifications button in BottomNav, stable testid (line 197 of BottomNav.tsx)
- `[aria-label="Create new session"]` — the "New" button in BottomNav (line 215 of BottomNav.tsx)

Any of these is rendered as part of `BottomNav` before the search input hydrates, making them earlier and more reliable indicators that React has mounted and the global Ctrl+Shift+K listener is registered.

## 6. `openInCreationMode` duplicate count and pattern

**6 spec files** each define their own private `openInCreationMode` function:

1. `tests/e2e/session-create-new-worktree.spec.ts` (line 12)
2. `tests/e2e/session-create-directory.spec.ts` (line 8)
3. `tests/e2e/session-create-new-project.spec.ts` (line 11)
4. `tests/e2e/session-create-existing-worktree.spec.ts` (line 12)
5. `tests/e2e/session-creation-async.spec.ts` (line 11)
6. `tests/e2e/repo-path-picker-parity.spec.ts` (line 26)

All 6 follow an identical pattern:
```ts
async function openInCreationMode(page: Page) {
  await page.goto(BASE_URL, { waitUntil: 'domcontentloaded', timeout: 10000 });
  await page.waitForSelector('input[aria-label="Search sessions"]', { timeout: 15000 });
  await page.keyboard.press('Control+Shift+K');
  await expect(page.getByRole('radiogroup', { name: 'Session Type' })).toBeVisible({ timeout: 5000 });
}
```

The `OmnibarPage.ts` helper should expose this as `openInCreationMode()` and additionally expose `expandAdvancedSection()` for `existing_worktree` and `new_project` tests.

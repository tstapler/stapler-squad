# Build-vs-Buy: OmnibarPage Helper

## Decision: POM class in `tests/e2e/pages/OmnibarPage.ts`

**Verdict:** Create a new Page Object Model class. It is the only option consistent with the codebase's existing patterns and the project's E2E test conventions.

---

## What the codebase tells us

### `tests/e2e/pages/SessionsPage.ts` — the template to follow

The existing POM files share a uniform structure:
- Constructor receives `Page`, assigns named `Locator` properties from `page.getBy*()` / `page.locator()` calls.
- Public async methods encapsulate multi-step interactions (e.g. `createBashSession` opens the omnibar, clicks radio buttons, fills text, waits for navigation — all without exposing a raw `Locator`).
- 37 page helpers already exist in `tests/e2e/pages/`; `OmnibarPage.ts` would be entry #38.

The omnibar is already partially leaking into `SessionsPage` via `createBashSession()` (lines 54–80): it clicks `newSessionButton`, clicks a radio, fills a textbox, clicks "Advanced Options", selects a program option, then clicks the submit button. That method is a good blueprint for `OmnibarPage` and should be moved there once the new class exists.

### `tests/e2e/fixtures/` — not Playwright fixtures

The directory contains only shell scripts (`alt-screen-scroll-fixture.sh`, `probe-fixture.sh`, `tray-terminal-fixture.sh`, `fake-question-pane.sh`) and JSON data files (`next-baseline.json`, `route-smoke-allow.json`, `route-titles.json`). There are **no TypeScript Playwright fixture files** here. The project does not use Playwright's `extend(test)` fixture pattern at all.

### `tests/e2e/helpers/` — functional utilities, not page wrappers

Helpers (`session-client.ts`, `base-url.ts`, `feature-flag.ts`, `wait.ts`, `theme-fixtures.ts`, etc.) are functional modules: RPC clients, URL resolvers, waits, viewport profiles. None wrap `Page` or `Locator`. The helpers layer is for infrastructure; the pages layer is for UI interaction abstractions.

---

## Option analysis

| Option | Assessment |
|---|---|
| **Pure inline helper** (duplicated per spec) | Ruled out. With 10 spec files sharing the same omnibar interaction surface, any locator change requires 10 edits. The `openInCreationMode` pattern already in use is the problem being solved, not the template to replicate. |
| **POM class `OmnibarPage.ts`** | **Recommended.** Matches the existing 37-file pattern. Centralizes all locator strings (`getByRole('radiogroup', …)`, `getByRole('radio', …)`, keyboard shortcuts). Single-file update when UI changes. |
| **Playwright fixtures pattern** | Not used anywhere in the project. Introducing it would require a `fixtures.ts` shim and changes to `playwright.config.ts`; the marginal benefit (auto-injection) is not worth diverging from an established pattern across 37 existing files. |
| **Grow `SessionsPage` with `openOmnibar()`** | Counterproductive. `SessionsPage` is already 80+ lines with omnibar concerns bleeding in (`createBashSession`, `newSessionButton`, `createSessionSubmitButton`). The right migration is to move those into `OmnibarPage` and have `SessionsPage.createBashSession` delegate to it, not to add more. |

---

## Recommended abstraction level for `OmnibarPage`

Expose **higher-level async methods**, not raw `Locator` properties. Rationale:
- Every existing page helper exposes async methods that combine a locator lookup with an interaction (click, fill, wait). Raw locators are only stored as named properties so the method bodies can reference them without re-querying.
- The failing tests use `keyboard.press('Control+Shift+K')`, `getByRole('radiogroup', { name: … })`, `getByRole('radio', { name: … })`, and `waitForSelector(…)`. These map cleanly to methods like `open()`, `selectCreationMode(name)`, `getCreationModeGroup()`, and `waitForReady()`.
- Callers should not need to know whether the omnibar is a dialog, a panel, or a drawer — that is exactly what the POM layer hides.

Suggested public surface:

```typescript
export class OmnibarPage {
  constructor(page: Page) { … }

  async open(): Promise<void>                        // presses Control+Shift+K
  async openViaButton(): Promise<void>               // clicks newSessionButton
  async selectCreationMode(name: string | RegExp): Promise<void>  // clicks radio
  creationModeGroup(): Locator                       // getByRole('radiogroup', …)
  async fillSessionName(name: string): Promise<void>
  async submit(): Promise<void>                      // clicks omnibar-create-session-button
  async waitForReady(): Promise<void>                // waitForSelector on omnibar root
}
```

`SessionsPage.createBashSession` can then delegate to `OmnibarPage` for the creation flow, keeping its own return-value logic (parsing the session ID from the URL).

---

## Summary

- **Choose:** POM class in `tests/e2e/pages/OmnibarPage.ts`.
- **Abstraction:** Higher-level async methods; locators as private/readonly named members, not part of the public API.
- **Migration path:** Move omnibar-specific locators and logic out of `SessionsPage` and into `OmnibarPage`; have `SessionsPage.createBashSession` delegate.

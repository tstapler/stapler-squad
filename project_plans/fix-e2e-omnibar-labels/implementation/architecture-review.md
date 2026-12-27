# Architecture Review: fix-e2e-omnibar-labels
**Date**: 2026-11-04
**Verdict**: CONCERNS (0 blockers, 3 concerns)

> ADR-000-architecture-constitution.md does not exist in this repo; review applied the four prescribed lenses plus existing POM patterns from `tests/e2e/pages/`.

---

## Blockers

None.

---

## Concerns

- [ ] **Story 1.1.1 (OmnibarPage) — SRP: `openFromUrl` mixes page setup with navigation+interaction.**
  `openFromUrl` performs four distinct concerns in one method: (1) register an `addInitScript` side-effect, (2) navigate via `page.goto`, (3) wait for a readiness anchor, and (4) fire a keyboard shortcut and assert the radiogroup is visible. The `addInitScript` registration is a one-time page-setup concern; `goto` is navigation; the keyboard press and radiogroup assertion are interaction. The method's own JSDoc warns callers they must call it "first in beforeEach or the start of a test, before any other page interaction" — that coupling constraint is real and belongs in a structural split, not a comment. Recommendation: split into `setupPage()` (registers addInitScript, can be called in a shared `beforeEach`) and `open(url)` (goto + wait + keyboard press + radiogroup assertion). This matches how `SessionsPage` separates `goto()` from `waitForSessionList()`.

- [ ] **Story 1.1.1 (OmnibarPage) — Unverified DOM assumption: "More" button scoped to `this.radioGroup`.**
  `selectSessionType` does `this.radioGroup.getByRole('button', { name: /More/i })`. This assumes the "More" toggle button is a DOM descendant of the element that carries `role="radiogroup"` and `aria-label="Session Type"`. If the button is a sibling of the radiogroup container (a common layout pattern for "show more" disclosures), the scoped query returns an empty locator and `.click()` will timeout rather than throw a helpful error. No DOM evidence is cited in the plan or research. Recommendation: open the app, inspect the actual DOM structure of the creation panel, and confirm the button is inside the radiogroup — or scope to the nearest shared ancestor using a `data-testid` on the panel wrapper (acceptable since it is a test-infrastructure concern, not production behaviour).

- [ ] **Story 1.1.1 / SessionsPage — Parallel overlapping omnibar abstraction left unaddressed.**
  After this plan lands, there will be two independent paths into the omnibar: `SessionsPage.createBashSession` (opens via `newSessionButton.click()`, then selects a radio inline) and `OmnibarPage.openFromUrl` (opens via keyboard shortcut). Both own radio-label strings; a future label change must be updated in both places. The plan correctly limits scope to the failing tests and does not claim to unify all omnibar usage, so this is not a blocker — but it should be recorded as explicit deferred debt. Recommendation: add a `// TODO(omnibar-pom): migrate createBashSession to OmnibarPage once this is stable` comment in `SessionsPage.ts` so the next author is not surprised.

---

## Nitpicks

- `selectSessionType` queries radios globally (`this.page.getByRole('radio', { name: ... })`) rather than scoped to `this.radioGroup`. Safe now because no `SESSION_TYPE_LABELS` value collides with the "Open as" sub-group labels, but the method's field name `radioGroup` implies scoped intent. Using `this.radioGroup.getByRole('radio', ...)` would make the scoping explicit and match the intent (contingent on the DOM-shape concern above being resolved).

- Readiness anchor is inconsistent across stories: Stories 1.4.1 and 1.4.3 use the union selector `'input[aria-label="Search sessions"], [aria-label="Create new session"]`; Story 1.4.2 uses `'[aria-label="Bottom navigation"]'`. Each choice is locally documented but there is no central rationale. If `OmnibarPage.openFromUrl` already owns the union selector, `session-creation-async.spec.ts` (which has its own `openInCreationMode` that this plan deliberately leaves in place) should use the same anchor for consistency.

- The `catch { /* ignore */ }` block inside the `addInitScript` callback silently swallows `SecurityError` from `localStorage.setItem` in private/strict-storage contexts. In that case the onboarding overlay will appear and every subsequent omnibar open will fail with an unrelated timeout. Better to let the error propagate (it surfaces as a page evaluation error in Playwright traces) or log via `console.warn`.

- Story 1.3.2 recommends removing `page.screenshot` calls from `omnibar-backlog-intent-confirm.spec.ts` without an AC requiring this. Removing side-effect-only code during a locator-fix chore is out of scope and risks a revert request; leave a TODO or file a separate issue instead.

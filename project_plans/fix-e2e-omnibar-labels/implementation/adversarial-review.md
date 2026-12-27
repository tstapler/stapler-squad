# Adversarial Review: fix-e2e-omnibar-labels

**Date**: 2026-11-04
**Verdict**: BLOCKED

## Blockers

- [x] **OmnibarPage.openFromUrl readiness anchor breaks all desktop-viewport specs** — RESOLVED — union selector covers both viewports. The plan was updated to use `'input[aria-label="Search sessions"], [aria-label="Create new session"]'`. Verified: `SessionList.css.ts` lines 131–153 show `searchInput` has no `display: none` at any viewport (the `max-width: 768px` media query only adjusts `minWidth`/`flex`, never hides the element). Additionally, `[aria-label="Create new session"]` appears in `SessionList.tsx` line 979 (the toolbar button, always visible) in addition to `BottomNav.tsx` line 215 (mobile-only), so both legs of the union selector match at desktop. The selector is viewport-safe.

## Concerns

- [ ] **`one-off-session.spec.ts` radio label fix is implied but not explicitly tasked** — `getByRole('radio', { name: /one.off/i })` does not match the new label `'Temporary (no git)'` (regex requires the substring "one" + any char + "off", which is absent from the new label string). Epic 1.4 names this spec file and calls out replacing `getByText('New Session').click()`, but no task line explicitly says "update regex to match new label." AC1 covers it in principle; the story task list does not. An implementer following only the task list would ship a half-fixed spec that fails on every radio interaction assertion.

- [ ] **`session-create-new-worktree.spec.ts` scope classification is inconsistent** — The plan counts this spec's 4 rows in the 90 PR-#1166 casualties, and Epic 1.2 would edit its radio locator. The triage file (`baseline-fail-triage.json`) puts these same 4 rows under `stale-baseline-passes-on-next-without-changes`, meaning CI already passes them without changes. The source still has `getByRole('radio', { name: 'New Worktree' })` (line 22), but the production label is `'New branch (isolated)'`. If these tests genuinely pass today, the label mismatch needs an explanation before the implementer edits the spec (they might re-break something that accidentally works). If they fail, the triage categorization is wrong. Either way, the ambiguity needs resolution before Epic 1.2 touches this file.

- [ ] **`alias.spec.ts` and `omnibar-backlog-intent-confirm.spec.ts` have no onboarding dismissal and do not use OmnibarPage** — The plan correctly adds `addInitScript` onboarding dismissal inside `OmnibarPage.openFromUrl`. But those two specs have their own `beforeEach` navigation patterns and will not call `openFromUrl`. After replacing `getByText('New Session').click()` with `keyboard.press('Control+Shift+K')`, the 800ms onboarding timer can fire between SPA hydration and the keypress, causing the modal to block omnibar registration. The plan has no task that adds onboarding dismissal to `alias.spec.ts`'s `beforeEach` or to `omnibar-backlog-intent-confirm.spec.ts`'s inline `page.goto`.

- [ ] **Phase 2 baseline deletion is not gated on a passing test run** — The plan removes 90 rows from `next-e2e-baseline.json` without first verifying all 90 tests actually pass with the fixed specs. If any test remains broken after Phase 1 (e.g. the radio-label fix for one-off-session, or a timing race introduced by the POM), deleting its baseline row turns a known expected failure into a silent flaky test that passes the CI gate by accident. The story should require running the affected specs and confirming green before committing the baseline edit.

## Minors

- `omnibar-backlog-intent-confirm.spec.ts` writes screenshots to the hardcoded path `tests/e2e/screenshots/omnibar-backlog-typing.png`. With `E2E_WORKERS > 1`, parallel slots stomp each other's files. The plan doesn't address this pre-existing issue; if this spec is touched, it's worth fixing to `slotTmp('screenshots/...')`. Not in scope but worth flagging.

- Plan's `selectSessionType()` uses `/More/i` (case-insensitive flag). The existing, proven version in `repo-path-picker-parity.spec.ts` uses `/More/` without the flag and already works. Using the flag is harmless but inconsistent; drop it to match the established pattern.

- `session-create-directory.spec.ts` label: spec uses `'Directory'` but actual session-type label is `'Existing folder'`. Epic 1.2 covers this. Noted only because "Directory" is also a valid label inside the "Open as" sub-selector under New Project mode, so an implementer using `getByRole('radio', { name: 'Directory' })` without scoping to the right radiogroup could silently test the wrong radio if they refactor carelessly.

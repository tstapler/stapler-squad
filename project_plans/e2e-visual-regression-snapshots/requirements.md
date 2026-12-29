# Requirements: e2e Visual Regression Snapshots (Fix/Regenerate)

**Item ID:** ba8c8494-1356-4e18-b005-20df331d025c  
**Date:** 2026-11-04  
**Category:** test

---

## Problem Statement

`visual-regression.spec.ts` ("omnibar open" and "session list empty state") fails on every CI run
because the committed baseline snapshots are either missing or drifted relative to the current UI.
Three distinct root causes exist:

1. **Theme fixture ENOENT (already fixed).** The `themeFixturePath()` helper now uses
   `path.join(__dirname, '..', 'fixtures', ...)`, so the `matrix-theme.{slot}.json`,
   `cyberpunk77-theme.{slot}.json`, etc. files are found relative to the helper module, not the
   working directory. This fix is already in `tests/e2e/helpers/theme-fixtures.ts`.

2. **Chromium snapshot drift.** `tests/e2e/tests/snapshots/chromium/visual-regression.spec.ts/omnibar-open.png`
   (and likely `session-list-empty.png`) differ from what the current Bun build renders by >1%
   pixel ratio (observed: 62432 px / ratio 0.07, limit 0.01). The committed snapshots predate
   recent UI changes and need to be regenerated against the CI Playwright Noble image.

3. **chromium-dom snapshots missing.** No committed snapshots exist under
   `tests/e2e/tests/snapshots/chromium-dom/visual-regression.spec.ts/`. Playwright writes the
   actual screenshot on first run (which always passes that run), but the next run compares against
   a non-existent committed file and fails. `chromium-dom` is a gating project in CI
   (`run-ci-shard.sh` passes `--project=chromium-dom`).

All four affected test/project combinations (`chromium × 2`, `chromium-dom × 2`) carry
`"class": "fail"` in `tests/e2e/baseline/next-e2e-baseline.json`, making them non-gating today.
Fixing them means the class must be updated to `"pass"` so the comparator gates on regressions.

---

## Scope

### In Scope
- Regenerate `chromium` project snapshots (`omnibar-open.png`, `session-list-empty.png`) using
  the same Playwright Noble Docker image as CI.
- Create initial `chromium-dom` project snapshots (`omnibar-open.png`, `session-list-empty.png`)
  using the same environment.
- Update `tests/e2e/baseline/next-e2e-baseline.json` to change the four affected entries from
  `"class": "fail"` to `"class": "pass"`.
- Document the regeneration procedure (which Docker command, which Playwright flags) in
  `docs/how-to/update-visual-snapshots.md`.
- Decide whether to exclude `visual-regression.spec.ts` from the `chromium` and `chromium-dom`
  projects (keeping it only in the theme-specific `visual-*` projects which are local-only) or to
  keep it in both.

### Out of Scope
- The `visual-matrix`, `visual-cyberpunk77`, `visual-wh40k`, `visual-clean` projects: they do not
  run in CI (not in `run-ci-shard.sh`'s `--project` list) and their snapshots are already committed.
- Adding new visual regression test cases.
- Changing the pixel-diff threshold (1% / 0.01 ratio).

---

## Acceptance Criteria

1. `npx playwright test visual-regression.spec.ts --project=chromium` passes without
   `--update-snapshots` on the CI Playwright Noble Docker image.
2. `npx playwright test visual-regression.spec.ts --project=chromium-dom` passes without
   `--update-snapshots` on the CI Playwright Noble Docker image.
3. The four entries in `next-e2e-baseline.json` for `visual-regression.spec.ts` × (`chromium`,
   `chromium-dom`) have `"class": "pass"`.
4. `bun-expected-diff.json` does not list any `visual-regression.spec.ts` entries.
5. `make ci` exits 0 (or the CI `e2e-bun` job green) with no visual-regression comparator
   findings of severity `fail`.
6. A `docs/how-to/update-visual-snapshots.md` how-to exists explaining how to regenerate snapshots
   when intentional UI changes are made, including the exact Docker run command that replicates CI.

---

## Constraints

- Snapshots must be generated inside `mcr.microsoft.com/playwright:v{VERSION}-noble` to match CI
  font rasterization and GPU emulation (`--use-gl=swiftshader`). Snapshots generated on a local
  Manjaro machine will not match CI.
- The Playwright version must match the version pinned in `tests/e2e/bun.lock` (resolved by the
  `e2e-env` CI job via `grep -oE '"@playwright/test@..."'`).
- The binary under test must be a Bun build (same as `e2e-binary-bun` CI job).
- The theme-fixture ENOENT fix is already applied; this item does not touch `theme-fixtures.ts`.

---

## Open Owner Decisions

- **Which workflow?** Options:
  a. Add a GitHub Actions `workflow_dispatch` job `update-visual-snapshots` that runs
     `--update-snapshots`, commits, and pushes to the branch. (Fully automated, requires write
     token.)
  b. Document a Docker-based local procedure using the pinned Noble image. (Manual, no CI change.)
  c. Exclude `visual-regression.spec.ts` from `chromium` and `chromium-dom` via `testIgnore` and
     keep it only in `visual-*` theme projects (local-only). The baseline entries disappear;
     visual regressions are caught locally only.

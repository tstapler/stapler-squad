# Research: e2e Visual Regression Snapshots

**Date:** 2026-11-04

---

## Current State (Verified)

### Snapshot Directories

```
tests/e2e/tests/snapshots/
  chromium/visual-regression.spec.ts/
    omnibar-open.png       ← EXISTS but drifted (62432 px diff, ratio 0.07 > 0.01 limit)
    session-list-empty.png ← EXISTS (drift status unconfirmed in item; likely also stale)
  chromium-dom/            ← MISSING ENTIRELY (directory not in tree)
  visual-clean/visual-regression.spec.ts/
    omnibar-open.png       ← EXISTS
    session-list-empty.png ← EXISTS
  visual-cyberpunk77/visual-regression.spec.ts/ ← EXISTS (both PNGs)
  visual-matrix/visual-regression.spec.ts/      ← EXISTS (both PNGs)
  visual-wh40k/visual-regression.spec.ts/       ← EXISTS (both PNGs)
```

Verified with `find tests/e2e/tests/snapshots -type f`.

### Which Projects Run in CI

`tests/e2e/scripts/run-ci-shard.sh` hardcodes:
```bash
projects=(--project=chromium --project=chromium-dom --project=mobile-chromium)
```
The `visual-matrix`, `visual-cyberpunk77`, `visual-wh40k`, `visual-clean` projects are **local-only**.
`chromium` and `chromium-dom` both run `visual-regression.spec.ts` because the spec is not in their
`testIgnore` lists.

### Baseline Classification

`tests/e2e/baseline/next-e2e-baseline.json` (line ~122455–122600):
- `visual-regression.spec.ts` × `chromium` × `omnibar open` → `"class": "fail"`
- `visual-regression.spec.ts` × `chromium` × `session list empty state` → `"class": "fail"`
- `visual-regression.spec.ts` × `chromium-dom` × `omnibar open` → `"class": "fail"`
- `visual-regression.spec.ts` × `chromium-dom` × `session list empty state` → `"class": "fail"`

The comparator (`scripts/e2e-baseline-compare.ts`, line ~372):
> baseline class 'fail' now passes cleanly on Bun (N/N runs) -- reported, not a gate requirement.

So these failures are **known, tolerated, non-gating**. Fixing them and updating the baseline to
`"class": "pass"` will make them gating.

### Fail-Triage Linkage

`tests/e2e/baseline/baseline-fail-triage.json` lists `visual-regression.spec.ts: 11` entries under
a category with `coveredBy1208: ["visual-regression.spec.ts"]`, meaning PR #1208 (Bun parity) was
supposed to address these. Issue #1188 is cited as the visual-regression tracking issue.

### Theme Fixture Path (ENOENT)

`tests/e2e/helpers/theme-fixtures.ts` currently uses:
```ts
return path.join(__dirname, '..', 'fixtures', `${name}-theme.${slot}.json`);
```
This is correct — `__dirname` resolves to the `helpers/` directory, so `..` gives `tests/e2e/`.
The theme JSON files (`matrix-theme.{slot}.json`, etc.) are **generated at runtime** in
`global-setup.ts` (line 56–58):
```ts
fs.writeFileSync(themeFixturePath(name, slot), JSON.stringify(fixture));
```
They are not committed to the repo. They only exist on disk after `global-setup.ts` runs.

### Snapshot Path Template

`playwright.config.ts` line 164:
```ts
snapshotPathTemplate: 'tests/snapshots/{projectName}/{testFilePath}/{arg}{ext}',
```
Snapshots live under `tests/e2e/tests/snapshots/{projectName}/visual-regression.spec.ts/{name}.png`
(the `testFilePath` for `visual-regression.spec.ts` is `visual-regression.spec.ts`).

### CI Playwright Image

`build.yml` (line ~419):
```yaml
image: mcr.microsoft.com/playwright:v${{ needs.e2e-env.outputs.playwright-version }}-noble
```
Version is pinned via `tests/e2e/bun.lock`. The `e2e-env` job extracts it:
```bash
v=$(grep -oE '"@playwright/test@[0-9]+\.[0-9]+\.[0-9]+"' tests/e2e/bun.lock | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+')
```

### Visual Regression Spec

`visual-regression.spec.ts`:
- Calls `page.emulateMedia({ reducedMotion: "reduce" })` and `localStorage.setItem("stapler-squad:onboarded","true")`.
- Uses `maxDiffPixelRatio: 0.01` and `animations: "disabled"`.
- Uses `waitForTimeout(500)` for a settle delay.
- Chromium projects use `launchOptions: { args: ['--use-gl=swiftshader', '--disable-gpu-sandbox'] }`.
- chromium-dom uses `launchOptions: { args: ['--disable-webgl', '--disable-3d-apis', '--disable-gpu-sandbox'] }`.

---

## Root Cause Analysis

### Why are the chromium snapshots drifted?

The committed `omnibar-open.png` was generated at some earlier commit when the UI looked different.
Since then, one or more UI changes (Omnibar redesign, theme changes, font updates, etc.) changed
pixel output without regenerating the snapshot. The 62432 px diff at a 1280×800 viewport is ~6.1%
of total pixels (1,024,000 px), well above the 1% limit.

### Why are the chromium-dom snapshots missing?

The `chromium-dom` project was added to CI (`run-ci-shard.sh`) after the visual snapshots were
originally committed. No one ran `--update-snapshots --project=chromium-dom` to seed the initial
baselines. Playwright auto-writes the actual screenshot on the first run (passes), but the written
file is in the CI worker's ephemeral filesystem, not committed to the repo.

### Why do the visual-* theme project snapshots exist but chromium-dom's don't?

The theme projects are local-only. Someone ran `--update-snapshots` for them locally and committed
the results. chromium-dom was never given the same treatment.

---

## Options Analysis

### Option A: GitHub Actions `workflow_dispatch` to regenerate snapshots

Add a workflow that:
1. Checks out the branch.
2. Builds the Bun binary.
3. Runs `npx playwright test visual-regression.spec.ts --update-snapshots --project=chromium --project=chromium-dom` inside the same Noble image.
4. Commits and pushes updated PNGs.

**Pros:** Reproducible, CI-environment guaranteed, easy to trigger for future UI changes.  
**Cons:** Requires write access token for push; adds a new workflow; PNGs bloat git history.

### Option B: Docker-based local regeneration procedure

Document:
```bash
PW_VERSION=$(grep -oE '"@playwright/test@[0-9.]+' tests/e2e/bun.lock | head -1 | grep -oE '[0-9.]+')
docker run --rm -v "$(pwd):/workspace" -w /workspace/tests/e2e \
  mcr.microsoft.com/playwright:v${PW_VERSION}-noble \
  bash -c "bun install && npx playwright test visual-regression.spec.ts --update-snapshots --project=chromium --project=chromium-dom"
# Then git add and commit the new PNGs
```

**Pros:** No new CI workflow; snapshots match CI; dev has control.  
**Cons:** Manual, requires Docker; slightly awkward with binary dependency.

### Option C: Exclude `visual-regression.spec.ts` from `chromium` and `chromium-dom`

Add to those projects' `testIgnore`:
```ts
testIgnore: [...existingIgnores, '**/visual-regression.spec.ts'],
```
Visual regression then only runs in the `visual-*` theme projects (local-only).

**Pros:** Eliminates the CI snapshot drift problem entirely; no binary environment dependency.  
**Cons:** Visual regressions are no longer gated in CI at all; reduces test coverage signal.

### Recommended

Option A (automated workflow_dispatch) for long-term maintainability. Option B as an immediate
tactical fix while the workflow is built. Option C is acceptable only if the owner decides CI
visual regression is not worth maintaining.

---

## Files to Touch

| File | Change |
|---|---|
| `tests/e2e/tests/snapshots/chromium/visual-regression.spec.ts/*.png` | Regenerate |
| `tests/e2e/tests/snapshots/chromium-dom/visual-regression.spec.ts/*.png` | Create (new dir) |
| `tests/e2e/baseline/next-e2e-baseline.json` | Update 4 entries: `"class": "fail"` → `"class": "pass"` |
| `docs/how-to/update-visual-snapshots.md` | New doc explaining regeneration procedure |
| `.github/workflows/update-visual-snapshots.yml` | (Option A only) New workflow |
| `CLAUDE.md` reference table | Add entry for the new how-to doc |

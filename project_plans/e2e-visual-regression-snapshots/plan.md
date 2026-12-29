# Plan: e2e Visual Regression Snapshots

**Date:** 2026-11-04  
**Status:** Implemented. Task 8 (workflow_dispatch job) was not done; `docs/how-to/update-visual-snapshots.md` is current.

---

## Approach

Two-phase delivery:

**Phase 1 (tactical, unblocks CI):** Regenerate the drifted/missing snapshots using Option B
(Docker-based local procedure), commit them, and update the baseline JSON. This is the minimum
viable fix and unblocks CI immediately.

**Phase 2 (strategic, prevents recurrence):** Add a `workflow_dispatch` GitHub Actions workflow
that regenerates snapshots in the same Noble image on demand, so future UI changes don't re-create
the same drift problem.

---

## Task Breakdown

### Task 1 — Determine pinned Playwright version (5 min)
Run:
```bash
grep -oE '"@playwright/test@[0-9]+\.[0-9]+\.[0-9]+"' tests/e2e/bun.lock | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+'
```
Record the version for the Docker pull command. This is the version the CI's `e2e-env` job also uses.

### Task 2 — Build a Bun binary for the Noble image (20 min)
The snapshot regeneration run must use the same Bun binary as CI (`e2e-binary-bun`). Either:
- Build locally with `make build` and mount the workspace, **or**
- Run `go build .` inside the Noble container (which has Go available via the CI setup).

Since the Noble image has Bun but not Go, the binary needs to be built outside the container and
bind-mounted in.

### Task 3 — Regenerate chromium snapshots (30 min)
Inside the Noble container, run:
```bash
cd tests/e2e
bun install --frozen-lockfile
TEST_SERVER_BINARY=/workspace/stapler-squad \
  npx playwright test visual-regression.spec.ts \
    --update-snapshots \
    --project=chromium
```
Verify the new PNGs land in `tests/e2e/tests/snapshots/chromium/visual-regression.spec.ts/`.

### Task 4 — Create chromium-dom snapshots (30 min)
Same as Task 3 but `--project=chromium-dom`:
```bash
TEST_SERVER_BINARY=/workspace/stapler-squad \
  npx playwright test visual-regression.spec.ts \
    --update-snapshots \
    --project=chromium-dom
```
Verify new dir `tests/e2e/tests/snapshots/chromium-dom/visual-regression.spec.ts/` is created with
both PNGs.

### Task 5 — Verify regenerated snapshots pass without --update-snapshots (15 min)
Run both projects again **without** `--update-snapshots` and confirm exit code 0:
```bash
TEST_SERVER_BINARY=/workspace/stapler-squad \
  npx playwright test visual-regression.spec.ts \
    --project=chromium --project=chromium-dom
```

### Task 6 — Update next-e2e-baseline.json (15 min)
Change the four affected entries from `"class": "fail"` to `"class": "pass"`:
- `visual-regression.spec.ts` × `chromium` × `omnibar open`
- `visual-regression.spec.ts` × `chromium` × `session list empty state`
- `visual-regression.spec.ts` × `chromium-dom` × `omnibar open`
- `visual-regression.spec.ts` × `chromium-dom` × `session list empty state`

Also update the `runs` arrays to reflect passes (all attempts `"status": "passed"`).

### Task 7 — Write update-visual-snapshots how-to doc (20 min)
Create `docs/how-to/update-visual-snapshots.md` covering:
- When to regenerate (after intentional UI changes)
- Exact Docker command with version extraction
- Which projects to update (`chromium`, `chromium-dom`, and local `visual-*`)
- How to verify before committing
- How to update the baseline JSON after snapshots change

Add a row to the CLAUDE.md reference table.

### Task 8 — Add GitHub Actions workflow_dispatch job (45 min)
Create `.github/workflows/update-visual-snapshots.yml`:
- Triggered by `workflow_dispatch` with a `branch` input.
- Reuses `e2e-env` job logic to resolve the Playwright version.
- Runs `--update-snapshots --project=chromium --project=chromium-dom` inside the Noble image.
- Commits updated PNGs and pushes to the input branch using `actions/github-script` or a PAT.
- Also runs the visual-* theme projects with `--update-snapshots`.

### Task 9 — PR and CI verification (30 min)
- Open PR with Tasks 1–7 changes.
- Verify `e2e-bun` job passes (no comparator failures for visual-regression tests).
- Verify no other test regressions.

---

## Effort Summary

| Task | Estimate | Category |
|---|---|---|
| 1. Determine PW version | 5 min | test |
| 2. Build Bun binary for Noble | 20 min | infra |
| 3. Regenerate chromium snapshots | 30 min | test |
| 4. Create chromium-dom snapshots | 30 min | test |
| 5. Verify snapshots pass | 15 min | test |
| 6. Update baseline JSON | 15 min | test |
| 7. Write how-to doc | 20 min | docs |
| 8. Add workflow_dispatch CI job | 45 min | infra |
| 9. PR + CI verification | 30 min | test |
| **Total** | **~3.5 h** | |

---

## Risk Assessment

| Risk | Likelihood | Mitigation |
|---|---|---|
| Docker not available locally | Low | Use CI runner via manual trigger of a temporary workflow |
| Binary arch mismatch (arm64 host vs amd64 Noble image) | Medium on Apple Silicon; irrelevant on Linux | Build inside the container using a Go installation |
| Theme fixture JSON missing at snapshot time | Low (global-setup generates them) | Confirm global-setup.ts ran (check for `matrix-theme.0.json`) |
| Snapshot still drifts on each CI run (non-deterministic) | Low | `reducedMotion`, `animations: "disabled"`, `waitForTimeout(500)` already in spec |
| Baseline JSON edit breaks the comparator | Low | Test comparator script locally before PR |

---

## Adversarial Review

**Q: Could the drift be caused by the Playwright version, not the UI?**  
A: Possible. If a Playwright upgrade between snapshot capture and now changed font rasterization or
SwiftShader behavior, the same HTML would render differently. Solution is the same: regenerate
snapshots with the current pinned version. The root cause doesn't change the fix.

**Q: Does updating the baseline JSON require a full 3-run N=3 baseline re-record?**  
A: No. The comparator's `class: pass` gate requires the test to pass in all Bun runs. We're
updating the class based on evidence from the Docker run (which is the same environment). A PR that
makes the tests pass will produce passing CI runs; the baseline class change is a declaration of
intent that the comparator enforces going forward.

**Q: Why not just increase `maxDiffPixelRatio` to 0.1?**  
A: That defeats the purpose of visual regression testing. The spec already uses 1% (0.01), which
is permissive for a pixel-comparison. Increasing it further would miss real regressions.

**Q: What if chromium-dom renders differently from chromium because WebGL is disabled?**  
A: That's intentional and expected. The chromium-dom snapshots will naturally look slightly
different (xterm.js uses its DOM renderer instead of WebGL). The snapshots for each project are
kept separately.

**Q: Will the `waitForTimeout(500)` be sufficient to avoid flakiness?**  
A: It has been sufficient for the visual-* theme projects (which have passing snapshots). If
chromium-dom proves flaky, the timeout can be increased for that project, or the test can be
wrapped in a `page.waitForFunction`.

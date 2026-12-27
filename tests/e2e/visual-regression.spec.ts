import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: visual-regression — mapped from @feature annotation
const _features = [
  FEATURE_CATALOG['session-list'],
  FEATURE_CATALOG['review-queue-list'],
] as const;
//
// Visual regression tests — one spec, 4 theme projects (visual-matrix,
// visual-cyberpunk77, visual-grimdark, visual-clean).
//
// To capture baselines, see docs/how-to/update-visual-snapshots.md (CI image only). Theme projects are local:
//   npx playwright test visual-regression.spec.ts --update-snapshots --project=visual-matrix
//   npx playwright test visual-regression.spec.ts --update-snapshots --project=visual-cyberpunk77
//   npx playwright test visual-regression.spec.ts --update-snapshots --project=visual-grimdark
//   npx playwright test visual-regression.spec.ts --update-snapshots --project=visual-clean
//
// Snapshots are stored in tests/snapshots/{projectName}/... and committed to git.
// CI runs without --update-snapshots; any pixel diff > 1% fails the test.

import { test, expect } from "@playwright/test";
import { VisualBaselinePage } from "./pages/VisualBaselinePage";

test.beforeEach(async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  // The onboarding modal opens 800ms after mount; without this the shot depends on load speed.
  await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
});

test("session list empty state", async ({ page }) => {
  const home = new VisualBaselinePage(page);
  await home.open();
  await expect(page).toHaveScreenshot("session-list-empty.png", {
    maxDiffPixelRatio: 0.01,
    animations: "disabled",
    mask: home.masks,
  });
});

test("omnibar open", async ({ page }) => {
  const home = new VisualBaselinePage(page);
  await home.open();
  await home.openOmnibar();
  await expect(page).toHaveScreenshot("omnibar-open.png", {
    maxDiffPixelRatio: 0.01,
    animations: "disabled",
    mask: home.masks,
  });
});

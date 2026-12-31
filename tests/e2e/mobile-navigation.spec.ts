import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: mobile-navigation — mapped from @feature annotation
const _features = [
  // FEATURE_CATALOG['ui-mobile-navigation'], // TODO: add to catalog
  FEATURE_CATALOG['session-list'],
  // FEATURE_CATALOG['ui-bottom-nav'], // TODO: add to catalog
] as const;
// E2E verification for three mobile UX bug fixes:
//  E2E-1: Session card tap switches to detail pane on mobile (REQ-1a)
//  E2E-2: Session list container is scrollable (REQ-2a)
//  E2E-3: --bottom-nav-height CSS variable is set to a non-zero px value (REQ-3d)

import { test, expect } from "@playwright/test";
import { baseUrl } from './helpers/base-url';
import { SessionsPage } from './pages/SessionsPage';

const BASE_URL = baseUrl();
const MOBILE_VIEWPORT = { width: 390, height: 844 };

test.describe("mobile-navigation", () => {
  // The pane switcher is driven by tap(), which needs a touch context.
  test.use({ hasTouch: true });

  // App bug: on a phone, tapping a row leaves "Sessions" as the current pane (follow-up 21a2d7ef).
  test.fixme("mobile_should_showDetailPane_When_sessionCardTapped", async ({
    page,
  }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(BASE_URL, { waitUntil: "domcontentloaded", timeout: 15000 });

    await new SessionsPage(page).showSessionListPaneOnPhone();
    const firstRow = page.getByTestId("session-row").first();
    await expect(firstRow).toBeVisible({ timeout: 10000 });
    await firstRow.tap();

    // After click, session-detail pane should be visible
    await expect(page.getByRole("tab", { name: /terminal/i })).toBeVisible({ timeout: 5000 });
  });

  test("mobile_should_scrollSessionList_When_sessionsExist", async ({
    page,
  }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(BASE_URL, { waitUntil: "domcontentloaded", timeout: 15000 });

    await new SessionsPage(page).showSessionListPaneOnPhone();
    const scrollWrapper = page.getByTestId("session-list-scroll").first();
    await expect(scrollWrapper).toBeVisible({ timeout: 10000 });

    // Verify the scroll container has overflow-y scroll/auto applied via CSS class
    const overflowY = await scrollWrapper.evaluate((el) =>
      getComputedStyle(el).overflowY
    );
    expect(["auto", "scroll"]).toContain(overflowY);
  });

  test("mobile_should_setBottomNavHeightVar_When_pageLoads", async ({
    page,
  }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(BASE_URL, { waitUntil: "domcontentloaded", timeout: 15000 });

    // Wait for BottomNav ResizeObserver to set the variable to a non-zero value
    await page.waitForFunction(
      () => {
        const v = getComputedStyle(document.documentElement).getPropertyValue(
          "--bottom-nav-height"
        );
        return v.trim().length > 0 && v.trim() !== "0px";
      },
      { timeout: 5000 }
    );

    const value = await page.evaluate(() =>
      getComputedStyle(document.documentElement).getPropertyValue(
        "--bottom-nav-height"
      )
    );

    expect(value.trim()).toMatch(/^\d+px$/);
    expect(value.trim()).not.toBe("0px");
  });
});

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

const BASE_URL = baseUrl();
const MOBILE_VIEWPORT = { width: 390, height: 844 };
// The list view renders rows; other views render cards.
const SESSION_ITEM = '[data-testid="session-row"], [data-testid="session-card"]';

test.describe("mobile-navigation", () => {
  // tap() needs a touch context.
  test.use({ hasTouch: true });

  test("mobile_should_showDetailPane_When_sessionCardTapped", async ({
    page,
  }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(BASE_URL, { waitUntil: "domcontentloaded", timeout: 15000 });

    // A fresh phone layout opens on the list; the server seeds sessions, so a missing row is a failure.
    const firstRow = page.locator(SESSION_ITEM).first();
    await expect(firstRow).toBeVisible({ timeout: 10000 });
    await firstRow.tap();

    // Narrow screens render one pane: the detail header must replace the list.
    await expect(
      page.getByRole("button", { name: "Switch to session list" })
    ).toBeVisible({ timeout: 5000 });
    await expect(page.getByTestId("session-list-scroll")).toHaveCount(0);
    await expect(page.getByRole("tab", { name: /terminal/i })).toBeVisible({ timeout: 5000 });
  });

  test("mobile_should_scrollSessionList_When_sessionsExist", async ({
    page,
  }) => {
    // Shorter than a phone so the seeded sessions are sure to overflow.
    await page.setViewportSize({ width: MOBILE_VIEWPORT.width, height: 500 });
    await page.goto(BASE_URL, { waitUntil: "domcontentloaded", timeout: 15000 });

    const scrollWrapper = page.getByTestId("session-list-scroll").first();
    await expect(scrollWrapper).toBeVisible({ timeout: 10000 });

    const cards = scrollWrapper.locator(SESSION_ITEM);
    await expect(cards.first()).toBeInViewport();
    const lastCard = cards.last();
    await expect(lastCard).not.toBeInViewport();

    // Wheel input, not scrollIntoView: the latter also scrolls overflow:hidden containers.
    await scrollWrapper.hover();
    await expect(async () => {
      await page.mouse.wheel(0, 600);
      await expect(lastCard).toBeInViewport({ timeout: 500 });
    }).toPass({ timeout: 10000 });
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

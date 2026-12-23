// @feature review-queue
/**
 * The owner's Android phone (see OWNER_ANDROID) with Gboard open: nothing may extend past the right edge.
 * The keyboard is modelled by openAndroidKeyboard (visual viewport shrink + scroll event); a real IME stays on
 * the owner device checklist.
 */
import { expect, test, type Page } from "@playwright/test";
import { SessionClient } from "./helpers/session-client";
import { baseUrl } from "./helpers/base-url";
import { ReviewQueuePage, type QueueFixtureItem } from "./pages/ReviewQueuePage";
import { OWNER_ANDROID, OWNER_ANDROID_DPR, measureHorizontalOverflow, openAndroidKeyboard } from "./helpers/viewport-profiles";

// 63 items with a long next-session name: the owner's header ("Item 1 of 63") and tray ("Next: stapler-squad-bazel") widths.
const ITEMS: QueueFixtureItem[] = Array.from({ length: 63 }, (_, i) => ({
  sessionId: i === 0 ? "s-stuck" : `s-${i}`,
  sessionName: i === 0 ? "dotfiles" : i === 1 ? "stapler-squad-bazel" : `session-${i}`,
}));

async function expectNoOverflow(page: Page, label: string): Promise<void> {
  const report = await measureHorizontalOverflow(page);
  expect(report.scrollWidth, `${label}: page scrollWidth vs ${report.innerWidth}`).toBeLessThanOrEqual(report.innerWidth);
  expect(report.clipped, `${label}: elements past the right edge`).toEqual([]);
}

test.describe("owner Android with keyboard", () => {
  test.use({ ...OWNER_ANDROID.use, deviceScaleFactor: OWNER_ANDROID_DPR });

  test("the review detail does not overflow right, before or after the keyboard opens", async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("stapler-squad-mobile-keyboard-visible-s-stuck", "true"));
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-stuck").tap();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.screenshot({ path: test.info().outputPath("closed.png") });
    await expectNoOverflow(page, "keyboard closed");
    await openAndroidKeyboard(page);
    await expect(page.locator("html")).toHaveAttribute("data-vkb", "1");
    await page.screenshot({ path: test.info().outputPath("open.png") });
    await expectNoOverflow(page, "keyboard open");
  });

  test("the live terminal view (toolbar and soft-key rows) does not overflow right with the keyboard open", async ({ page }) => {
    const client = new SessionClient(baseUrl());
    const title = `e2e-android-kb-${Date.now()}`;
    const { id } = await client.createIdleSession(title, "/tmp");
    try {
      await client.waitForSessionsActive([title], 20000);
      await page.addInitScript((sid) => localStorage.setItem(`stapler-squad-mobile-keyboard-visible-${sid}`, "true"), id);
      await page.goto(`${baseUrl()}/?session=${id}`, { waitUntil: "domcontentloaded" });
      await expect(page.getByTestId("toolbar-toggle")).toBeVisible({ timeout: 10_000 });
      await expect(page.getByTestId("mobile-key").first()).toBeVisible();
      await page.screenshot({ path: test.info().outputPath("term-closed.png") });
      await expectNoOverflow(page, "terminal, keyboard closed");
      await openAndroidKeyboard(page);
      await expect(page.locator("html")).toHaveAttribute("data-vkb", "1");
      await page.screenshot({ path: test.info().outputPath("term-open.png") });
      await expectNoOverflow(page, "terminal, keyboard open");
    } finally {
      await client.deleteSession(id, true).catch(() => {});
    }
  });
});

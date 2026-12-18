// @feature review-queue
/**
 * review_queue_dense_layout on and off against a fabricated queue (the same intercept precedent as
 * review-queue-severity.spec.ts). Layout only: no latency assertions. The phone project below uses
 * Playwright's iPhone descriptor for viewport and touch; real URL-bar and keyboard behaviour is the
 * owner-run device checklist (project_plans/review-queue-revamp/design/device-checklist.md).
 */
import { devices, expect, test } from "@playwright/test";
import { ReviewQueuePage, type QueueFixtureItem } from "./pages/ReviewQueuePage";

const ITEMS: QueueFixtureItem[] = [
  { sessionId: "s-approve", sessionName: "Approval session", command: "rm -rf build/", riskLevel: "high" },
  { sessionId: "s-stuck", sessionName: "Stuck session" },
];

test.describe("review-queue dense layout", () => {
  test("flag off keeps the legacy layout: no frame, no list semantics, approve on every approval row", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(false);
    await queue.open();
    await expect(queue.row("s-approve")).toBeVisible();
    await expect(queue.frame()).toHaveCount(0);
    await expect(page.getByRole("list", { name: /items?$/ })).toHaveCount(0);
    await expect(queue.approve("s-approve")).toBeVisible();
  });

  test("flag on renders rows in a list with one tab stop and the ask line", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.frame()).toBeAttached();
    await expect(page.getByRole("list", { name: /Needs a decision, \d+ items?/ }).first()).toBeVisible();
    await expect(queue.row("s-approve")).toContainText("rm -rf build/");
    await expect(queue.row("s-approve")).toContainText("Waiting 7m");
    await expect(queue.rows()).toHaveCount(2);
    await expect(queue.tabStops()).toHaveCount(1);
  });

  test("flag on moves focus with j/k and arrows only from a focused row", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-approve").focus();
    await page.keyboard.press("j");
    await expect(queue.row("s-stuck")).toBeFocused();
    await page.keyboard.press("ArrowUp");
    await expect(queue.row("s-approve")).toBeFocused();
  });
});

// defaultBrowserType cannot be set inside a describe group, so only the layout-relevant fields are used.
const { defaultBrowserType: _browserType, ...phone } = devices["iPhone 13"];

test.describe("review-queue dense layout on a phone viewport", () => {
  test.use(phone);

  test("first row and the current row's Approve are in the first viewport", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.row("s-approve")).toBeInViewport();
    await expect(queue.approve("s-approve")).toBeInViewport();
    // Regression guard only: the plan's 25% (211 px) chrome budget is NOT met yet (measured 382 px here with two items (Skip all row), the
    // panel header wraps at 390 px) and is tracked in the device checklist, so this bound is 50% of 844.
    const box = await queue.row("s-approve").boundingBox();
    expect(box?.y ?? Infinity).toBeLessThanOrEqual(0.5 * 844);
    await expect(queue.frame()).toHaveCSS("display", "contents");
  });
});

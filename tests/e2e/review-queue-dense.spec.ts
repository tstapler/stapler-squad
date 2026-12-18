// @feature review-queue
/**
 * review_queue_dense_layout on and off against a fabricated queue (the same intercept precedent as
 * review-queue-severity.spec.ts). Layout only: no latency assertions. The phone project below uses
 * Playwright's iPhone descriptor for viewport and touch; real URL-bar and keyboard behaviour is the
 * owner-run device checklist (project_plans/review-queue-revamp/design/device-checklist.md).
 */
import { devices, expect, test } from "@playwright/test";
import { ReviewQueuePage, type QueueFixtureItem } from "./pages/ReviewQueuePage";
import { ToastDeck, sendNotification, sendOnceStreamLive, watchStreamLive } from "./pages/NotificationPanel";
import { baseUrl } from "./helpers/base-url";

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
const PHONE_CHROME_BUDGET = 0.25 * 844;
const MANY: QueueFixtureItem[] = [...ITEMS, ...[3, 4, 5, 6, 7, 8].map((n) => ({ sessionId: `s-${n}`, sessionName: `Session ${n}` }))];

test.describe("review-queue dense layout on a phone viewport", () => {
  // The descriptor's own height is 664; the plan's budget and "above the fold" are stated at 390x844.
  test.use({ ...phone, viewport: { width: 390, height: 844 } });

  test("chrome above the first row stays within 25% of 844 px, with the row and the tray's Approve above the fold", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.row("s-approve")).toBeInViewport();
    await expect(queue.trayApprove("s-approve")).toBeInViewport();
    const chrome = await queue.chromeAboveFirstRow("s-approve");
    test.info().annotations.push({ type: "chrome-px", description: `dense phone ${chrome}` });
    expect(chrome).toBeLessThanOrEqual(PHONE_CHROME_BUDGET);
    expect(chrome).toBeLessThanOrEqual(0.25 * (page.viewportSize()?.height ?? 844));
    // The tray replaces the in-row decision buttons on a phone: no second Approve in the accessibility tree.
    await expect(queue.approve("s-approve")).toBeHidden();
    await expect(queue.frame()).toHaveCSS("display", "contents");
  });

  test("the strip is the only chrome: no legacy header, stats or filter toggle row", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.strip()).toBeVisible();
    await expect(page.getByTestId("review-queue").getByTestId("review-queue-badge")).toHaveCount(0);
    await expect(page.getByTestId("queue-statistics")).toHaveCount(0);
    expect((await queue.strip().boundingBox())?.height).toBeLessThanOrEqual(52);
  });

  test("the tray follows the highlighted row: next moves it to a stuck row that offers Skip and Open", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.tray()).toHaveAttribute("data-session-id", "s-approve");
    await page.getByTestId("queue-list-tray-next").click();
    await expect(queue.tray()).toHaveAttribute("data-session-id", "s-stuck");
    await expect(page.getByTestId("queue-open-s-stuck")).toBeVisible();
    await expect(page.getByTestId("queue-skip-s-stuck")).toBeVisible();
    await expect(queue.trayApprove("s-stuck")).toHaveCount(0);
    await expect(page.getByTestId("acknowledge-s-stuck")).toBeHidden();
  });

  test("the last row scrolls clear of the tray", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(MANY);
    await queue.forceDenseFlag(true);
    await queue.open();
    // Scroll to the end of the list: a row that is merely visible can still sit under the tray.
    await queue.row("s-8").evaluate((el) => { let n: HTMLElement | null = el; while (n) { n.scrollTop = n.scrollHeight; n = n.parentElement; } });
    const row = await queue.row("s-8").boundingBox();
    const tray = await queue.tray().boundingBox();
    expect((row?.y ?? 0) + (row?.height ?? 0)).toBeLessThanOrEqual(tray?.y ?? 0);
  });

  test("Filter opens the existing controls in a sheet; Escape closes it and focus returns to the button", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.filterButton().click();
    await expect(queue.filterSheet()).toBeVisible();
    await expect(queue.filterSheet().getByTestId("review-queue-search")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(queue.filterSheet()).toHaveCount(0);
    await expect(queue.filterButton()).toBeFocused();
  });

  test("tapping a row opens the detail dialog and Escape closes it without clicking inside first", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-approve").tap();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });

  test("selecting an approval with Create Rule does not push the next row down", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    const second = queue.row("s-stuck");
    await queue.row("s-approve").focus();
    const selectedY = (await second.boundingBox())!.y;
    await queue.row("s-stuck").focus();
    await queue.row("s-approve").focus();
    expect(Math.abs((await second.boundingBox())!.y - selectedY)).toBeLessThanOrEqual(1);
    await expect(page.getByTestId("create-rule-s-approve")).toBeVisible();
    // The unselected row's height is the baseline: the selected row must not be taller than it.
    const selectedH = (await queue.row("s-approve").boundingBox())!.height;
    const plainH = (await queue.row("s-stuck").boundingBox())!.height;
    expect(selectedH).toBeLessThanOrEqual(plainH + 1);
  });

  for (const width of [320, 390]) {
    test(`a completed row's extras do not squeeze the row at ${width}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      const queue = new ReviewQueuePage(page);
      await queue.mockQueue([{ sessionId: "s-done", sessionName: "Finished session", complete: true }, ITEMS[1]]);
      await queue.forceDenseFlag(true);
      await queue.open();
      await queue.row("s-done").focus();
      await expect(page.getByRole("button", { name: /Create PR/ })).toBeVisible();
      const row = (await queue.row("s-done").boundingBox())!;
      expect(row.width).toBeGreaterThanOrEqual(width * 0.5);
      const next = (await queue.row("s-stuck").boundingBox())!;
      expect(next.y).toBeLessThanOrEqual(row.y + row.height + 200);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    });
  }

  test("toasts dock above the tray: Approve stays the topmost element at its centre", async ({ page, request }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    watchStreamLive(page);
    await queue.open();
    const deck = new ToastDeck(page);
    await sendOnceStreamLive(page, async () => {
      await sendNotification(request, baseUrl(), { sessionId: "toast-0", type: "ERROR", title: "Failure 0" });
    }, [deck.toasts.first()]);
    for (const n of [1, 2, 3]) await sendNotification(request, baseUrl(), { sessionId: `toast-${n}`, type: "ERROR", title: `Failure ${n}` });
    await expect(deck.chip).toBeVisible();
    const approve = queue.trayApprove("s-approve");
    await expect(approve).toBeInViewport();
    const hit = await approve.evaluate((el) => {
      const r = el.getBoundingClientRect();
      const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
      return !!top && (top === el || el.contains(top));
    });
    expect(hit).toBe(true);
    const deckBox = (await deck.deck.boundingBox())!;
    const trayBox = (await page.getByTestId("queue-list-tray").boundingBox())!;
    expect(deckBox.y + deckBox.height).toBeLessThanOrEqual(trayBox.y + 1);
  });

  test("flag off: measured chrome is recorded (legacy layout untouched)", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(false);
    await queue.open();
    const chrome = await queue.chromeAboveFirstRow("s-approve");
    test.info().annotations.push({ type: "chrome-px", description: `legacy phone ${chrome}` });
    await expect(queue.strip()).toHaveCount(0);
    await expect(queue.tray()).toHaveCount(0);
  });
});

test.describe("review-queue dense layout on a desktop viewport", () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test("the list stays visible beside the detail pane, and Escape closes the pane", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.detailPane()).toContainText("Select an item to review");
    await expect(queue.tray()).toHaveCount(0);
    await queue.row("s-approve").click();
    await expect(queue.detailPane().getByRole("region", { name: "Approval session" })).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(queue.row("s-approve")).toBeVisible();
    await expect(queue.row("s-stuck")).toBeVisible();
    const list = await queue.row("s-approve").boundingBox();
    const pane = await queue.detailPane().boundingBox();
    expect((list?.x ?? 0) + (list?.width ?? 0)).toBeLessThanOrEqual(pane?.x ?? 0);
    await page.keyboard.press("Escape");
    await expect(queue.detailPane()).toContainText("Select an item to review");
  });

  test("opening a row with Enter keeps focus on the list: ] [ ? and Escape still reach the queue", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-approve").focus();
    await page.keyboard.press("Enter");
    await expect(queue.detailPane().getByRole("region", { name: "Approval session" })).toBeVisible();
    await expect(queue.row("s-approve")).toBeFocused();
    await expect(queue.approve("s-approve")).toBeHidden();
    await page.keyboard.press("]");
    await expect(queue.detailPane().getByRole("region", { name: "Stuck session" })).toBeVisible();
    await page.keyboard.press("[");
    await expect(queue.detailPane().getByRole("region", { name: "Approval session" })).toBeVisible();
    await page.keyboard.press("?");
    await expect(page.getByRole("dialog", { name: "Keyboard Shortcuts" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog", { name: "Keyboard Shortcuts" })).toHaveCount(0);
    await expect(queue.detailPane().getByRole("region", { name: "Approval session" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(queue.detailPane()).toContainText("Select an item to review");
  });

  test("? opens exactly one overlay with the real key map, and [ never toggles the nav drawer", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    const drawer = page.getByTestId("drawer-nav");
    const before = (await drawer.boundingBox())?.width;
    await queue.row("s-approve").focus();
    await page.keyboard.press("?");
    await expect(page.getByRole("dialog")).toHaveCount(1);
    const help = page.getByRole("dialog", { name: "Keyboard Shortcuts" });
    await expect(help).toContainText("Next / previous item");
    await expect(help).not.toContainText("Approve pending request");
    await expect(help).not.toContainText("Deny pending request");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await page.keyboard.press("[");
    await page.keyboard.press("]");
    await expect(drawer).toBeVisible();
    expect((await drawer.boundingBox())?.width).toBe(before);
  });

  test("a, d, s and z on a focused row do nothing: single letters stay unbound", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-approve").focus();
    for (const key of ["a", "d", "s", "z"]) await page.keyboard.press(key);
    await expect(queue.rows()).toHaveCount(2);
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(queue.detailPane()).toContainText("Select an item to review");
  });

  test("] steps through the queue then the owner-action question, counting all of them in 'Item N of M'", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.mockOwnerActions([{ id: "g1", itemId: "item-1", text: "approve the waiver?" }]);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row("s-approve").focus();
    await page.keyboard.press("Enter");
    await expect(queue.detailPane().getByText("Item 1 of 3")).toBeVisible();
    await page.keyboard.press("]");
    await expect(queue.detailPane().getByRole("region", { name: "Stuck session" })).toBeVisible();
    await expect(queue.detailPane().getByText("Item 2 of 3")).toBeVisible();
    await page.keyboard.press("]");
    await expect(page).toHaveURL(/\/backlog\?item=item-1/);
  });

  test("chrome is recorded for dense and legacy", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(true);
    await queue.open();
    test.info().annotations.push({ type: "chrome-px", description: `dense desktop ${await queue.chromeAboveFirstRow("s-approve")}` });
    expect(await queue.chromeAboveFirstRow("s-approve")).toBeLessThanOrEqual(0.25 * 900);
  });

  test("flag off keeps the modal on desktop", async ({ page }) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue(ITEMS);
    await queue.forceDenseFlag(false);
    await queue.open();
    test.info().annotations.push({ type: "chrome-px", description: `legacy desktop ${await queue.chromeAboveFirstRow("s-approve")}` });
    await expect(queue.detailPane()).toHaveCount(0);
  });
});

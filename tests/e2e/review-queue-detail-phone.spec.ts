// @feature review-queue
/**
 * Phone detail modal and informational-only list at 390x844 with the dense layout on. The soft keyboard is
 * emulated the way Android Chrome behaves: the layout viewport stays 844 px tall while --viewport-height (from
 * visualViewport) shrinks, which is what left a dead band above the panel. Real IME behaviour stays on the
 * owner device checklist (project_plans/review-queue-revamp/design/device-checklist.md).
 */
import { devices, expect, test, type Page } from "@playwright/test";
import { ReviewQueuePage, type QueueFixtureItem } from "./pages/ReviewQueuePage";

const { defaultBrowserType: _browserType, ...phone } = devices["iPhone 13"];
const VIEWPORT = { width: 390, height: 844 };
const KEYBOARD_VISIBLE = 465;
const MESSAGE = "Fixed the flaky test. Want me to open a PR?";
const ITEMS: QueueFixtureItem[] = [
  { sessionId: "s-done", sessionName: "Done session", informational: true, lastMessage: MESSAGE },
  { sessionId: "s-stuck", sessionName: "Stuck session" },
];

async function openDetail(page: Page, sessionId: string, items: QueueFixtureItem[] = ITEMS): Promise<ReviewQueuePage> {
  const queue = new ReviewQueuePage(page);
  await queue.mockQueue(items);
  await queue.forceDenseFlag(true);
  await queue.open();
  await queue.row(sessionId).tap();
  await expect(page.getByRole("dialog")).toBeVisible();
  return queue;
}

/** Emulates an open soft keyboard: visual viewport 465 px tall (the owner phone with Gboard open) inside the unchanged 844 px layout viewport. */
async function openSoftKeyboard(page: Page, visualHeight: number): Promise<void> {
  await page.evaluate((h) => {
    const root = document.documentElement;
    root.style.setProperty("--viewport-height", `${h}px`);
    root.style.setProperty("--viewport-offset-top", "0px");
    root.style.setProperty("--nav-clearance", "0px");
    root.dataset.vkb = "1";
  }, visualHeight);
}

test.describe("review-queue phone detail", () => {
  test.use({ ...phone, viewport: VIEWPORT });

  test("the detail fills the viewport: no dead band above it, and it ends at the viewport bottom", async ({ page }) => {
    await openDetail(page, "s-stuck");
    const box = await page.getByRole("dialog").boundingBox();
    expect(box?.y).toBeLessThanOrEqual(1);
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBeGreaterThanOrEqual(VIEWPORT.height - 1);
  });

  test("with the soft keyboard open the detail still starts at the top of the visible area and the actions row is fully visible", async ({ page }) => {
    await openDetail(page, "s-stuck");
    await openSoftKeyboard(page, KEYBOARD_VISIBLE);
    const dialog = await page.getByRole("dialog").boundingBox();
    expect(dialog?.y).toBeLessThanOrEqual(1);
    expect((dialog?.y ?? 0) + (dialog?.height ?? 0)).toBeLessThanOrEqual(KEYBOARD_VISIBLE + 1);
    const skip = await page.getByTestId("queue-tray-next").boundingBox();
    expect((skip?.y ?? 0) + (skip?.height ?? 0)).toBeLessThanOrEqual(KEYBOARD_VISIBLE + 1);
    await expect(page.getByTestId("queue-action-tray").getByTestId("queue-skip-s-stuck")).toBeInViewport({ ratio: 1 });
  });

  test("soft keys are two full rows with none off screen, and the terminal keeps at least 20% of the visible height", async ({ page }) => {
    // Headless Chromium reports a fine pointer, which hides the key row by default; the per-session choice turns it on.
    await page.addInitScript(() => localStorage.setItem("stapler-squad-mobile-keyboard-visible-s-stuck", "true"));
    await openDetail(page, "s-stuck");
    await openSoftKeyboard(page, KEYBOARD_VISIBLE);
    const keys = page.getByTestId("mobile-key");
    await expect(keys).toHaveCount(23);
    await expect(keys.filter({ visible: true })).toHaveCount(16);
    const tops: number[] = [];
    for (const key of await keys.filter({ visible: true }).all()) tops.push((await key.boundingBox())?.y ?? 0);
    // Rows are 44px tall; ^C's thicker border offsets it by a pixel.
    const rows = tops.sort((a, b) => a - b).filter((y, i) => i === 0 || y - tops[i - 1] > 10);
    // Ctrl combos sit behind "^…", so the grid is two rows rather than three.
    expect(rows).toHaveLength(2);
    for (const key of await keys.all()) if (await key.isVisible()) await expect(key).toBeInViewport({ ratio: 1 });
    const terminal = await page.getByTestId("terminal-drop-zone").boundingBox();
    expect((terminal?.height ?? 0) / KEYBOARD_VISIBLE).toBeGreaterThanOrEqual(0.2);
  });

  test("the ask is clamped and expands with More", async ({ page }) => {
    await openDetail(page, "s-done", [ITEMS[0]]);
    const text = page.getByTestId("ask-text");
    await expect(text).toContainText(MESSAGE);
    await expect(page.getByTestId("queue-ask-panel")).toContainText("Last message");
    await expect(page.getByTestId("queue-ask-panel")).not.toContainText("PastTenseVerb");
    await expect(page.getByTestId("ask-more")).toHaveAttribute("aria-expanded", "false");
    await page.getByTestId("ask-more").tap();
    await expect(page.getByTestId("ask-more")).toHaveAttribute("aria-expanded", "true");
  });
});

test.describe("review-queue phone list with only informational items", () => {
  test.use({ ...phone, viewport: VIEWPORT });

  test("informational rows open by default, the strip counts them, and the tray describes a visible row", async ({ page }) => {
    // mockQueue also closes the WatchReviewQueue WebSocket, so the strip counts only these two rows.
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue([{ sessionId: "s-done", sessionName: "Done session", informational: true, lastMessage: MESSAGE }, { sessionId: "s-idle", sessionName: "Idle session", informational: true }]);
    await queue.forceDenseFlag(true);
    await queue.open();
    await expect(queue.row("s-done")).toBeInViewport();
    await expect(page.getByTestId("queue-strip-count")).toHaveText("0 need you");
    await expect(page.getByTestId("queue-strip-info")).toHaveText("2 info");
    await expect(page.getByTestId("queue-list-tray-ask")).toContainText(MESSAGE);
    await expect(page.getByTestId("queue-list-tray-label")).toContainText("Item 1 of 2");
    await expect(queue.row("s-idle")).toContainText("Finished its turn. Waiting for your next instruction.");
  });
});

test.describe("review-queue phone detail screenshots", () => {
  test.use({ ...phone, viewport: VIEWPORT });
  for (const scheme of ["light", "dark"] as const) {
    test(`records the detail with the soft keyboard open (${scheme})`, async ({ page }) => {
      // "clean" is the default theme and renders dark, so each scheme names its real theme.
      await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
      await page.addInitScript(() => localStorage.setItem("stapler-squad-mobile-keyboard-visible-s-done", "true"));
      await openDetail(page, "s-done", [ITEMS[0]]);
      await expect(page.getByTestId("queue-ask-panel")).toBeVisible();
      await page.screenshot({ path: test.info().outputPath(`detail-${scheme}-closed-keyboard.png`) });
      await openSoftKeyboard(page, KEYBOARD_VISIBLE);
      await page.screenshot({ path: test.info().outputPath(`detail-${scheme}-open-keyboard.png`) });
      const terminal = await page.getByTestId("terminal-drop-zone").boundingBox();
      const share = (terminal?.height ?? 0) / KEYBOARD_VISIBLE;
      test.info().annotations.push({ type: "terminal-share", description: `${scheme}: ${share.toFixed(2)} of ${KEYBOARD_VISIBLE}px` });
      expect(share).toBeGreaterThanOrEqual(0.2);
      const bg = await page.getByTestId("queue-action-tray").evaluate((el) => getComputedStyle(el).backgroundColor);
      const [r, g, b] = bg.match(/\d+/g)!.map(Number);
      const luminance = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
      if (scheme === "light") expect(luminance, `light theme rendered ${bg}`).toBeGreaterThan(0.85);
      else expect(luminance, `dark theme rendered ${bg}`).toBeLessThan(0.3);
    });
  }
});

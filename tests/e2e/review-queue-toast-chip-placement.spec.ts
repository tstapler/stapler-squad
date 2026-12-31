// @feature review-queue, notification-toast-stack
/**
 * The phone toast deck ("Open tray - N needs you" chip with the keyboard open, a card plus "+N more" with it
 * closed) must never sit over the terminal soft-key row, the terminal or the action tray controls in the review
 * queue detail. The owner's Android screenshot showed the chip covering half the soft-key row. Playwright models the
 * soft keyboard through the visual viewport (openAndroidKeyboard); the real IME stays on the owner device checklist.
 */
import { devices, expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { ReviewQueuePage, type QueueFixtureItem } from "./pages/ReviewQueuePage";
import { ToastDeck, markAllNotificationsRead, sendNotification, sendOnceStreamLive, watchStreamLive } from "./pages/NotificationPanel";
import { GBOARD_CSS_PX, openAndroidKeyboard } from "./helpers/viewport-profiles";
import { baseUrl } from "./helpers/base-url";

const BASE_URL = baseUrl();
const { defaultBrowserType: _browserType, ...phone } = devices["iPhone 13"];

type Box = { x: number; y: number; width: number; height: number };
const intersects = (a: Box, b: Box) => a.x < b.x + b.width && a.x + a.width > b.x && a.y < b.y + b.height && a.y + a.height > b.y;

// Approve/Deny in the tray makes it the widest row; the stuck item gives the Skip-only row.
const ITEMS: QueueFixtureItem[] = [
  { sessionId: "s-ask", sessionName: "Ask session", command: "rm -rf build/" },
  { sessionId: "s-stuck", sessionName: "Stuck session" },
];

const SIZES = [
  { name: "390x844", viewport: { width: 390, height: 844 }, keyboard: GBOARD_CSS_PX },
  // The owner's 413px keyboard belongs to their 662px-wide phone; on 320x568 it would leave 155px, so use a Gboard-sized one.
  { name: "320x568", viewport: { width: 320, height: 568 }, keyboard: 266 },
  { name: "844x390", viewport: { width: 844, height: 390 }, keyboard: 190 },
] as const;

/**
 * Boxes of the elements a user can actually see: the topmost element at the box centre is the element itself, one of
 * its descendants, or the deck (a deck painted over the element is exactly the bug, so it must still count). An
 * element whose top is at or below the tray's top is under the tray (the cramped 320x568 and 844x390 cockpit tucks the
 * soft keys there with or without a toast), so it is not visible and the deck cannot be hiding it; tray buttons pass
 * `aboveTrayOnly = false` because they sit in the tray by design. A box is cut to the scroller that clips it.
 */
async function paintedBoxes(locator: Locator, deck: Locator, page: Page, aboveTrayOnly = true): Promise<Box[]> {
  const deckHandle = await deck.elementHandle();
  const trayTop = (await page.getByTestId("queue-action-tray").boundingBox())?.y ?? Infinity;
  const limit = aboveTrayOnly ? trayTop - 1 : Infinity;
  const boxes: Box[] = [];
  for (const el of await locator.all()) {
    const box = await el.boundingBox();
    if (!box || box.width <= 0 || box.height <= 0) continue;
    const shown = await el.evaluate((node, [deckNode, top]) => {
      const r = node.getBoundingClientRect();
      const x = r.x + r.width / 2, y = r.y + r.height / 2;
      let from = r.top, to = r.bottom;
      // A soft key scrolled out of the capped key rows (short screens) is not on screen, whatever its box says.
      for (let p = node.parentElement; p; p = p.parentElement) {
        if (getComputedStyle(p).overflowY !== "auto") continue;
        const clip = p.getBoundingClientRect();
        if (y < clip.top || y > clip.bottom) return null;
        from = Math.max(from, clip.top);
        to = Math.min(to, clip.bottom);
      }
      const hit = document.elementFromPoint(x, y);
      const painted = !!hit && (node.contains(hit) || (r.y < (top as number) && !!(deckNode as Element | null)?.contains(hit)));
      return painted ? { y: from, height: to - from } : null;
    }, [deckHandle, limit] as const);
    if (shown) boxes.push({ ...box, ...shown });
  }
  return boxes;
}

async function openDetailWithToasts(page: Page, request: Parameters<typeof sendNotification>[0], tag: string, sessionId: string): Promise<ToastDeck> {
  await page.addInitScript((id) => localStorage.setItem(`stapler-squad-mobile-keyboard-visible-${id}`, "true"), sessionId);
  watchStreamLive(page);
  const queue = new ReviewQueuePage(page);
  await queue.mockQueue(ITEMS);
  await queue.forceDenseFlag(true);
  await queue.open();
  await queue.row(sessionId).tap();
  await expect(page.getByTestId("queue-action-tray")).toBeVisible();
  // An item with a pending approval is read-only, so it has no soft-key row.
  if (sessionId === "s-stuck") await expect(page.getByTestId("mobile-key-row")).toBeAttached();
  const deck = new ToastDeck(page);
  await sendOnceStreamLive(page, () => sendNotification(request, BASE_URL, { sessionId: `${tag}-0`, type: "ERROR", title: "Failure 0" }), [deck.deck]);
  for (const i of [1, 2]) await sendNotification(request, BASE_URL, { sessionId: `${tag}-${i}`, type: "ERROR", title: `Failure ${i}` });
  return deck;
}

/** Waits until the deck and tray boxes stop moving (the chip slides in and the tray resizes around it). */
async function layoutSettled(page: Page, deck: ToastDeck): Promise<void> {
  const snapshot = () => page.evaluate(() => JSON.stringify(["queue-action-tray", "mobile-key-row", "terminal-drop-zone", "toast-stack"].map((id) => document.querySelector(`[data-testid="${id}"]`)?.getBoundingClientRect().toJSON() ?? null)));
  let last = "";
  await expect.poll(async () => { const now = await snapshot(); const same = now === last; last = now; return same; }, { intervals: [250], timeout: 10_000 }).toBe(true);
}

async function expectDeckClear(page: Page, deck: ToastDeck, testInfo: TestInfo, requireTerminalAndKeys: boolean): Promise<void> {
  await layoutSettled(page, deck);
  await page.screenshot({ path: testInfo.outputPath("deck.png") });
  const deckBox = (await deck.deck.boundingBox())!;
  expect(deckBox.height).toBeGreaterThan(0);
  const keyRow = await paintedBoxes(page.getByTestId("mobile-key-row"), deck.deck, page);
  const keys = await paintedBoxes(page.getByTestId("mobile-key"), deck.deck, page);
  const terminal = await paintedBoxes(page.getByTestId("terminal-drop-zone"), deck.deck, page);
  // The tray's own buttons: everything in it that is not part of the deck rendered inside it.
  const trayControls = await paintedBoxes(page.getByTestId("queue-action-tray").locator("button:not([data-testid='toast-stack'] button)"), deck.deck, page, false);
  // At 320x568 and 844x390 the cockpit already crushes the terminal to 0px and tucks the soft keys under the tray
  // (true without any toast), so there only a covered-by-deck element counts; 390x844 must show both.
  if (requireTerminalAndKeys) {
    expect(keyRow.length, "soft-key row painted").toBeGreaterThan(0);
    expect(terminal.length, "terminal painted").toBeGreaterThan(0);
  }
  expect(trayControls.length, "tray controls rendered").toBeGreaterThanOrEqual(2);

  const obstacles: [string, Box][] = [
    ...keyRow.map((b): [string, Box] => ["soft-key row", b]),
    ...keys.map((b): [string, Box] => ["soft key", b]),
    ...terminal.map((b): [string, Box] => ["terminal", b]),
    ...trayControls.map((b): [string, Box] => ["tray control", b]),
  ];
  for (const [what, box] of obstacles) {
    expect(intersects(deckBox, box), `deck ${JSON.stringify(deckBox)} overlaps ${what} ${JSON.stringify(box)}`).toBe(false);
  }
  const visual = await page.evaluate(() => ({ h: window.visualViewport?.height ?? window.innerHeight, w: window.innerWidth }));
  expect(deckBox.y).toBeGreaterThanOrEqual(0);
  expect(deckBox.y + deckBox.height).toBeLessThanOrEqual(visual.h + 1);
  expect(deckBox.x + deckBox.width).toBeLessThanOrEqual(visual.w + 1);
  testInfo.annotations.push({ type: "terminal-height", description: `${terminal[0]?.height.toFixed(0) ?? "none"}px of ${visual.h.toFixed(0)}px` });
}

for (const scheme of ["light", "dark"] as const) {
  for (const size of SIZES) {
    test.describe(`toast chip placement ${size.name} ${scheme}`, () => {
      test.use({ ...phone, viewport: size.viewport });
      test.setTimeout(90_000); // a cold page load plus the notification stream, three workers on one box

      for (const sessionId of ["s-ask", "s-stuck"]) {
        for (const keyboard of ["closed", "open"] as const) {
          test(`the deck clears the soft keys, terminal and tray controls: ${sessionId}, keyboard ${keyboard}`, async ({ page, request }, testInfo) => {
            const tag = `chip-${scheme}-${size.name}-${sessionId}-${keyboard}-${Date.now()}`;
            await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
            try {
              const deck = await openDetailWithToasts(page, request, tag, sessionId);
              if (keyboard === "open") {
                await openAndroidKeyboard(page, size.keyboard);
                await expect(page.locator("html")).toHaveAttribute("data-vkb", "1");
              }
              // In the detail the deck is the one-line entry in both keyboard states, never cards.
              await expect(deck.deck.getByText("Open tray - 3 need you")).toBeVisible();
              await expect(deck.deck).toBeVisible();

              await expectDeckClear(page, deck, testInfo, sessionId === "s-stuck" && size.name === "390x844");
            } finally {
              await markAllNotificationsRead(request, BASE_URL);
            }
          });
        }
      }
    });
  }
}

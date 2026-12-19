// @feature review-queue
/**
 * Phone detail across themes, sizes and an emulated soft keyboard: the action tray stays reachable, the toast
 * deck never covers it, the ask's "More" control passes WCAG AA in every theme, and a landscape phone gets the
 * phone layout. The keyboard is emulated with a fake visualViewport plus a magenta band where the keyboard
 * would be; real IME behaviour stays on the device checklist (project_plans/review-queue-revamp/design/device-checklist.md).
 */
import AxeBuilder from "@axe-core/playwright";
import { devices, expect, test, type Page } from "@playwright/test";
import { ReviewQueuePage } from "./pages/ReviewQueuePage";
import { ToastDeck, markAllNotificationsRead, sendNotification, sendOnceStreamLive, watchStreamLive } from "./pages/NotificationPanel";
import { baseUrl } from "./helpers/base-url";

const { defaultBrowserType: _browserType, ...phone } = devices["iPhone 13"];
const SIZES = [{ width: 390, height: 844 }, { width: 320, height: 568 }];
const THEMES = ["clean", "light", "dark"] as const;
const LONG = "Fixed the flaky test by pinning Math.random in the jittered backoff helper and re-running the whole suite twice. Want me to open a PR, or should I also squash the three fixup commits first and rebase onto main before pushing anything?";

/** Replaces window.visualViewport with a controllable one and paints a band where the keyboard would be. */
async function installFakeKeyboard(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const target = new EventTarget();
    const vv = {
      height: window.innerHeight, width: window.innerWidth, offsetTop: 0, offsetLeft: 0, scale: 1,
      addEventListener: target.addEventListener.bind(target), removeEventListener: target.removeEventListener.bind(target),
    };
    Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
    (window as unknown as { __kb: (px: number) => void }).__kb = (px) => {
      vv.height = window.innerHeight - px;
      let band = document.getElementById("__fakekb");
      if (!band) {
        band = document.createElement("div");
        band.id = "__fakekb";
        band.style.cssText = "position:fixed;left:0;right:0;bottom:0;background:#f0f;z-index:2147483647;pointer-events:none";
        document.body.appendChild(band);
      }
      band.style.height = `${px}px`;
      target.dispatchEvent(new Event("resize"));
    };
  });
}

async function setKeyboard(page: Page, px: number): Promise<void> {
  await page.evaluate((k) => (window as unknown as { __kb: (n: number) => void }).__kb(k), px);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}

type Box = { x: number; y: number; width: number; height: number };
const overlaps = (a: Box, b: Box) => a.x < b.x + b.width && a.x + a.width > b.x && a.y < b.y + b.height && a.y + a.height > b.y;

async function openDetail(page: Page, theme: string, sessionId: string, items: Parameters<ReviewQueuePage["mockQueue"]>[0]): Promise<ReviewQueuePage> {
  await installFakeKeyboard(page);
  await page.addInitScript((t) => localStorage.setItem("stapler-theme", t), theme);
  const queue = new ReviewQueuePage(page);
  await queue.mockQueue(items);
  await queue.forceDenseFlag(true);
  await queue.open();
  await queue.row(sessionId).tap({ position: { x: 12, y: 8 } });
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page.getByTestId("queue-action-tray")).toBeVisible();
  return queue;
}

for (const size of SIZES) {
  test.describe(`phone detail ${size.width}x${size.height}`, () => {
    test.use({ ...phone, viewport: size });

    for (const theme of THEMES) {
      test(`${theme}: the tray stays above the keyboard and the ask's More control passes AA`, async ({ page }) => {
        await openDetail(page, theme, "s-done", [{ sessionId: "s-done", sessionName: "Done session", complete: true, lastMessage: LONG }]);
        const dialogBg = await page.getByTestId("queue-action-tray").evaluate((el) => getComputedStyle(el).backgroundColor);
        const [r, g, b] = dialogBg.match(/\d+/g)!.map(Number);
        const luminance = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
        if (theme === "light") expect(luminance, `light theme must render light, got ${dialogBg}`).toBeGreaterThan(0.85);
        else expect(luminance, `${theme} theme must render dark, got ${dialogBg}`).toBeLessThan(0.3);

        for (const keyboard of [0, Math.round(size.height * 0.4)]) {
          await setKeyboard(page, keyboard);
          const visibleBottom = size.height - keyboard;
          for (const id of ["queue-tray-prev", "queue-tray-next", "queue-skip-s-done"]) {
            const box = await page.getByTestId("queue-action-tray").getByTestId(id).boundingBox();
            expect(box, `${id} present (keyboard ${keyboard})`).not.toBeNull();
            expect(box!.y + box!.height, `${id} stays above the keyboard`).toBeLessThanOrEqual(visibleBottom + 1);
            expect(box!.height, `${id} touch target`).toBeGreaterThanOrEqual(44 - 1);
          }
          // The More control is hidden while the keyboard is open, so it is checked with the keyboard closed.
          if (keyboard === 0) {
            const more = page.getByTestId("ask-more");
            await expect(more).toBeVisible();
            const axe = await new AxeBuilder({ page }).include('[data-testid="ask-more"]').withRules(["color-contrast"]).analyze();
            expect(axe.violations.map((v) => v.nodes.map((n) => n.any[0]?.message))).toEqual([]);
          }
        }
      });
    }
  });
}

test.describe("toasts on the phone detail", () => {
  test.use({ ...phone, viewport: SIZES[0] });

  for (const keyboard of [0, 338]) {
    test(`the toast deck never covers the action tray (keyboard ${keyboard ? "open" : "closed"})`, async ({ page, request }) => {
      watchStreamLive(page);
      await openDetail(page, "light", "s-appr", [
        { sessionId: "s-appr", sessionName: "Approve me", command: "rm -rf node_modules && bun install --frozen-lockfile" },
        { sessionId: "s-stuck", sessionName: "Stuck session" },
      ]);
      const deck = new ToastDeck(page);
      const stamp = Date.now();
      await sendOnceStreamLive(page, () => sendNotification(request, baseUrl(), { sessionId: `tt-${stamp}-0`, type: "ERROR", title: "Failure 0" }), [deck.deck]);
      await sendNotification(request, baseUrl(), { sessionId: `tt-${stamp}-1`, type: "ERROR", title: "Failure 1" });
      await setKeyboard(page, keyboard);
      await expect(deck.deck).toHaveAttribute("data-placement", "mobileAboveTray");
      const deckBox = (await deck.deck.boundingBox())!;
      const trayBox = (await page.getByTestId("queue-action-tray").boundingBox())!;
      expect(overlaps(deckBox, trayBox), `deck ${JSON.stringify(deckBox)} over tray ${JSON.stringify(trayBox)}`).toBe(false);
      try {
        for (const id of ["queue-tray-prev", "queue-tray-next", "queue-approve-s-appr", "queue-deny-s-appr"]) {
          const box = await page.getByTestId("queue-action-tray").getByTestId(id).boundingBox();
          if (box) expect(overlaps(deckBox, box), `${id} covered by the toast deck`).toBe(false);
        }
      } finally {
        await markAllNotificationsRead(request, baseUrl()); // unread history replays as toasts in later specs
      }
    });
  }
});

test.describe("landscape phone", () => {
  test.use({ ...phone, viewport: { width: 844, height: 390 } });

  test("with the keyboard open, Prev, Next and Skip stay above it", async ({ page }) => {
    await openDetail(page, "light", "s-stuck", [{ sessionId: "s-stuck", sessionName: "Stuck session" }]);
    const keyboard = 150;
    await setKeyboard(page, keyboard);
    for (const id of ["queue-tray-prev", "queue-tray-next", "queue-skip-s-stuck"]) {
      const box = await page.getByTestId("queue-action-tray").getByTestId(id).boundingBox();
      expect(box, id).not.toBeNull();
      expect(box!.y + box!.height, `${id} above the keyboard`).toBeLessThanOrEqual(390 - keyboard + 1);
    }
  });
});

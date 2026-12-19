// @feature modal-mobile-viewport, review-queue, mobile-keyboard
/**
 * The soft keyboard reaches a page two ways, and a modal must fill the visible area under both:
 *  - visual-viewport shrink (Chrome 108+ Android default, iOS Safari): innerHeight stays, visualViewport.height shrinks.
 *  - layout-viewport shrink (`interactive-widget=resizes-content`, Chrome Android before 108): innerHeight itself shrinks.
 * It also keeps a bottom safe-area inset reported while the keyboard is open (the 2026-12 dead band above Gboard on an
 * edge-to-edge Android phone) from padding a docked panel. The keyboard is emulated, not real: see
 * docs/how-to/test-mobile-keyboard-layout.md for the opt-in emulator run that uses a real Gboard.
 */
import { devices, expect, test, type Page } from "@playwright/test";
import { ReviewQueuePage } from "./pages/ReviewQueuePage";

const { defaultBrowserType: _browserType, ...phone } = devices["Pixel 7"];
const WIDTH = 390;
const HEIGHT = 844;
const KEYBOARD = 465;
/** A 3-button / gesture bar inset that Android Chrome keeps reporting under the keyboard. */
const STALE_INSET = 52;

async function openDetail(page: Page): Promise<void> {
  await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
  const queue = new ReviewQueuePage(page);
  await queue.mockQueue([{ sessionId: "s-stuck", sessionName: "Stuck session" }]);
  await queue.forceDenseFlag(true);
  await queue.open();
  await queue.row("s-stuck").tap();
  await expect(page.getByRole("dialog")).toBeVisible();
}

async function setSafeAreaBottom(page: Page, bottom: number): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { top: 0, left: 0, right: 0, bottom } });
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--safe-area-bottom"))).toBe(`${bottom}px`);
}

/** Emulates the keyboard as a visual-viewport shrink only; 0 closes it. */
async function setKeyboard(page: Page, keyboard: number): Promise<void> {
  await page.evaluate((kb) => {
    const vv = window.visualViewport;
    if (!vv) throw new Error("visualViewport is not available");
    Object.defineProperty(vv, "height", { configurable: true, get: () => window.innerHeight - kb });
    vv.dispatchEvent(new Event("resize"));
  }, keyboard);
}

/** Absolute gap (a dialog overflowing the visible area counts too) in CSS px between the visible area's bottom edge and the dialog's bottom edge. */
async function deadBand(page: Page): Promise<number> {
  return page.evaluate(() => {
    const vv = window.visualViewport;
    const box = document.querySelector('[role="dialog"][aria-label]')?.getBoundingClientRect();
    if (!vv || !box) throw new Error("no visualViewport or dialog");
    return Math.abs(Math.round(vv.offsetTop + vv.height - box.bottom));
  });
}

test.describe("detail modal fills the visible area above the soft keyboard", () => {
  test.use({ ...phone, viewport: { width: WIDTH, height: HEIGHT } });

  test("visual-viewport shrink with a stale bottom safe-area inset leaves no dead band", async ({ page }) => {
    await openDetail(page);
    await setSafeAreaBottom(page, STALE_INSET);
    await setKeyboard(page, KEYBOARD);
    await expect.poll(() => page.evaluate(() => document.documentElement.dataset.vkb)).toBe("1");
    await expect.poll(() => deadBand(page)).toBeLessThanOrEqual(1);
    await expect.poll(() => page.evaluate(() => document.documentElement.style.getPropertyValue("--safe-area-bottom"))).toBe("0px");
  });

  test("the safe-area inset returns when the keyboard closes", async ({ page }) => {
    await openDetail(page);
    await setSafeAreaBottom(page, STALE_INSET);
    await setKeyboard(page, KEYBOARD);
    await expect.poll(() => page.evaluate(() => document.documentElement.dataset.vkb)).toBe("1");
    await setKeyboard(page, 0);
    await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--safe-area-bottom"))).toBe(`${STALE_INSET}px`);
  });

  test("layout-viewport shrink (resizes-content) regression guard: the modal follows the shrunken window", async ({ page }) => {
    await openDetail(page);
    await page.setViewportSize({ width: WIDTH, height: HEIGHT - KEYBOARD });
    await expect.poll(() => page.evaluate(() => window.innerHeight)).toBe(HEIGHT - KEYBOARD);
    // No visual-viewport gap here, so the keyboard is not detected: the modal must follow innerHeight on its own.
    await expect.poll(() => deadBand(page)).toBeLessThanOrEqual(1);
    const bottom = await page.evaluate(() => document.querySelector('[role="dialog"][aria-label]')?.getBoundingClientRect().bottom ?? 0);
    expect(bottom).toBeLessThanOrEqual(HEIGHT - KEYBOARD + 1);
  });
});

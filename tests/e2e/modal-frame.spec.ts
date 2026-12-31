// @feature ui-modal, modal-mobile-viewport
/**
 * ModalFrame in a real browser: every variant stays inside the visible area (soft keyboard emulated through
 * visualViewport, with and without an iOS-style pan), traps focus, dismisses on Escape and backdrop, locks body
 * scroll and restores focus to the opener. Real IME behaviour stays on the owner device checklist.
 */
import { devices, expect, test, type Locator, type Page } from "@playwright/test";
import { baseUrl } from "./helpers/base-url";

const { defaultBrowserType: _browserType, ...phone } = devices["Pixel 7"];
const SIZES = [
  { name: "390x844", width: 390, height: 844, keyboard: 465 },
  { name: "320x568", width: 320, height: 568, keyboard: 280 },
] as const;
const SCHEMES = ["light", "dark"] as const;
const VARIANTS = ["dialog", "sheet", "drawer", "drawer-left"] as const;

async function setVisualViewport(page: Page, keyboard: number, offsetTop = 0): Promise<void> {
  await page.evaluate(({ keyboard, offsetTop }) => {
    const vv = window.visualViewport;
    if (!vv) throw new Error("visualViewport is not available");
    Object.defineProperty(vv, "height", { configurable: true, get: () => window.innerHeight - keyboard - offsetTop });
    Object.defineProperty(vv, "offsetTop", { configurable: true, get: () => offsetTop });
    vv.dispatchEvent(new Event("resize"));
  }, { keyboard, offsetTop });
  const expected = await page.evaluate(() => window.innerHeight);
  await expect.poll(() => page.evaluate(() => document.documentElement.style.getPropertyValue("--vv-height"))).toBe(`${expected - keyboard - offsetTop}px`);
}

async function expectInside(box: Locator, top: number, bottom: number): Promise<void> {
  await expect.poll(async () => {
    const b = await box.boundingBox();
    return b ? b.y >= top - 1 && b.y + b.height <= bottom + 1 : false;
  }).toBe(true);
}

for (const size of SIZES) {
  for (const scheme of SCHEMES) {
    test.describe(`ModalFrame at ${size.name} (${scheme})`, () => {
      test.use({ ...phone, viewport: { width: size.width, height: size.height } });

      for (const variant of VARIANTS) {
        test(`${variant}: inside the visible area with the keyboard closed, open and panned`, async ({ page }) => {
          await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
          await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
          await page.goto(`${baseUrl()}/test/modal-frame`, { waitUntil: "domcontentloaded" });
          await page.getByTestId(`open-${variant}`).click();
          const panel = page.getByTestId("modal-frame-panel");
          await expect(panel).toBeVisible();
          await expect(page.getByTestId("modal-frame-input")).toBeFocused();
          await expectInside(panel, 0, size.height);
          await page.screenshot({ path: test.info().outputPath(`${variant}-${scheme}-closed.png`) });

          await setVisualViewport(page, size.keyboard);
          await expectInside(panel, 0, size.height - size.keyboard);
          await expectInside(page.getByTestId("modal-frame-done"), 0, size.height - size.keyboard);
          await page.screenshot({ path: test.info().outputPath(`${variant}-${scheme}-keyboard.png`) });

          await setVisualViewport(page, size.keyboard, 40);
          await expectInside(panel, 40, size.height - size.keyboard);
        });
      }
    });
  }
}

test.describe("ModalFrame behaviour", () => {
  test.use({ ...phone, viewport: { width: 390, height: 844 } });

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
    await page.goto(`${baseUrl()}/test/modal-frame`, { waitUntil: "domcontentloaded" });
  });

  test("Escape closes it and focus returns to the opener", async ({ page }) => {
    const opener = page.getByTestId("open-dialog");
    await opener.focus();
    await opener.press("Enter");
    await expect(page.getByRole("dialog", { name: "dialog fixture" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(opener).toBeFocused();
    await expect(page.getByTestId("modal-frame-closes")).toHaveText("1");
  });

  test("a backdrop tap closes it, a tap inside does not", async ({ page }) => {
    await page.getByTestId("open-sheet").click();
    await page.getByTestId("modal-frame-input").tap();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.getByTestId("modal-frame-backdrop").tap({ position: { x: 5, y: 5 } });
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });

  test("Tab stays inside and body scroll is locked while open", async ({ page }) => {
    await page.getByTestId("open-dialog").click();
    for (let i = 0; i < 6; i += 1) {
      await page.keyboard.press("Tab");
      expect(await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))).toBe(true);
    }
    const bodyOverflow = () => page.evaluate(() => getComputedStyle(document.body).overflow);
    expect(await bodyOverflow()).toBe("hidden");
    await page.keyboard.press("Escape");
    await expect.poll(bodyOverflow).not.toBe("hidden");
  });

  test("is reduced-motion safe", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.getByTestId("open-dialog").click();
    const animation = await page.getByTestId("modal-frame-panel").evaluate((el) => getComputedStyle(el).animationName);
    expect(animation).toBe("none");
    await page.keyboard.press("Escape");
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.getByTestId("open-dialog").click();
    expect(await page.getByTestId("modal-frame-panel").evaluate((el) => getComputedStyle(el).animationName)).not.toBe("none");
  });
});

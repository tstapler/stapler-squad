// @feature ui-modal, modal-mobile-viewport
/**
 * The session, settings and system dialogs that moved onto ModalFrame, opened from the /test/modal-cluster-a fixture at
 * phone sizes in both colour schemes: the panel stays inside the visible area with the soft keyboard closed, open and
 * iOS-panned (emulated through visualViewport), the primary action is reachable, Escape closes and focus returns to the
 * opener. Real IME behaviour stays on the owner device checklist.
 */
import { devices, expect, test, type Locator, type Page } from "@playwright/test";
import { baseUrl } from "./helpers/base-url";

const { defaultBrowserType: _browserType, ...phone } = devices["Pixel 7"];
const SIZES = [
  { name: "390x844", width: 390, height: 844, keyboard: 465 },
  { name: "320x568", width: 320, height: 568, keyboard: 280 },
] as const;
const SCHEMES = ["light", "dark"] as const;

interface Fixture {
  id: string;
  role: "dialog" | "alertdialog";
  name: RegExp;
  /** Controls that must be reachable above the keyboard (scrolled into view inside the panel first). */
  actions: (page: Page) => Locator[];
}

const FIXTURES: Fixture[] = [
  { id: "backward-sync", role: "alertdialog", name: /Reflect GitHub status back/, actions: (p) => [p.getByTestId("backward-sync-confirm-confirm")] },
  { id: "pi-disable", role: "alertdialog", name: /pi approval extension/, actions: (p) => [p.getByTestId("pi-disable-warning-acknowledge")] },
  { id: "host-key", role: "alertdialog", name: /Verify host identity/, actions: (p) => [p.getByTestId("host-key-trust-confirm")] },
  { id: "restart-tmux", role: "alertdialog", name: /Restart the tmux server/, actions: (p) => [p.getByTestId("restart-tmux-confirm-confirm")] },
  { id: "board-complete", role: "alertdialog", name: /Stop/, actions: (p) => [p.getByTestId("board-complete-confirm-confirm")] },
  { id: "path-confirm", role: "dialog", name: /Create directory/, actions: (p) => [p.getByRole("button", { name: "Create & Open" })] },
  { id: "new-shell", role: "dialog", name: /New Shell/, actions: (p) => [p.getByRole("button", { name: "Spawn Shell" }), p.getByLabel("Name (optional)")] },
  { id: "import-preview", role: "dialog", name: /Import External Session/, actions: (p) => [p.getByTestId("import-preview-confirm-button")] },
  { id: "tag-editor", role: "dialog", name: /Edit Tags/, actions: (p) => [p.getByRole("button", { name: "Save Tags" })] },
  { id: "create-pr", role: "dialog", name: /Create Pull Request/, actions: (p) => [p.getByTestId("create-pr-cancel")] },
  { id: "workspace-switch", role: "dialog", name: /Switch Workspace/, actions: (p) => [p.getByRole("button", { name: "Cancel" })] },
  { id: "action-dialog", role: "dialog", name: /Create Checkpoint/, actions: (p) => [p.getByTestId("action-dialog-input"), p.getByTestId("action-dialog-save")] },
  { id: "tab-switcher", role: "dialog", name: /Open files/, actions: (p) => [p.getByRole("button", { name: "Close tab list" })] },
];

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

async function inside(box: Locator, top: number, bottom: number, scroll = false): Promise<void> {
  if (scroll) await box.scrollIntoViewIfNeeded();
  await expect.poll(async () => {
    const b = await box.boundingBox();
    return b ? b.y >= top - 1 && b.y + b.height <= bottom + 1 : false;
  }, { message: "element box inside the visible area" }).toBe(true);
}

async function openFixture(page: Page, scheme: string, id: string): Promise<void> {
  await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
  await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
  await page.goto(`${baseUrl()}/test/modal-cluster-a`, { waitUntil: "domcontentloaded" });
  await page.getByTestId(`open-${id}`).click();
}

for (const size of SIZES) {
  for (const scheme of SCHEMES) {
    test.describe(`cluster A dialogs at ${size.name} (${scheme})`, () => {
      test.use({ ...phone, viewport: { width: size.width, height: size.height } });

      for (const fx of FIXTURES) {
        test(`${fx.id}: inside the visible area, actions above the keyboard`, async ({ page }) => {
          await openFixture(page, scheme, fx.id);
          const panel = page.getByRole(fx.role, { name: fx.name });
          await expect(panel).toBeVisible();
          await inside(panel, 0, size.height);
          for (const action of fx.actions(page)) await inside(action, 0, size.height, true);
          await page.screenshot({ path: test.info().outputPath(`${fx.id}-${scheme}-closed.png`) });

          await setVisualViewport(page, size.keyboard);
          await inside(panel, 0, size.height - size.keyboard);
          for (const action of fx.actions(page)) await inside(action, 0, size.height - size.keyboard, true);
          await page.screenshot({ path: test.info().outputPath(`${fx.id}-${scheme}-keyboard.png`) });

          await setVisualViewport(page, size.keyboard, 40);
          await inside(panel, 40, size.height - size.keyboard);
        });
      }
    });
  }
}

test.describe("cluster A dialogs behave like ModalFrame", () => {
  test.use({ ...phone, viewport: { width: 390, height: 844 } });

  for (const fx of FIXTURES) {
    test(`${fx.id}: Escape closes it and focus returns to the opener`, async ({ page }) => {
      await openFixture(page, "light", fx.id);
      await expect(page.getByRole(fx.role, { name: fx.name })).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.getByRole(fx.role)).toHaveCount(0);
      await expect(page.getByTestId(`open-${fx.id}`)).toBeFocused();
    });
  }
});

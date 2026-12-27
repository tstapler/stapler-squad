// @feature modal-mobile-viewport, unfinished-work, workflows-management
/**
 * The unfinished-work and workflow dialogs that moved onto ModalFrame follow the visible area on a phone (soft keyboard
 * emulated through visualViewport, with and without an iOS-style pan): the panel sits inside the visible area and the
 * primary actions stay reachable. Dialogs the isolated server cannot seed (PR dialogs, commit-and-push, worktree diff,
 * workflow run, rule templates) are covered by jest.
 */
import { devices, expect, test, type Locator, type Page } from "@playwright/test";
import { baseUrl } from "./helpers/base-url";
import { enableBacklogFeatureFlag } from "./pages/BacklogMutations";

const { defaultBrowserType: _browserType, ...phone } = devices["Pixel 7"];
const SIZES = [
  { name: "390x844", width: 390, height: 844, keyboard: 465 },
  { name: "320x568", width: 320, height: 568, keyboard: 280 },
] as const;
const SCHEMES = ["light", "dark"] as const;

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

/** `scroll` brings a control inside the panel's own scroller into view first: it must be reachable, not already visible. */
async function inside(box: Locator, top: number, bottom: number, scroll = false): Promise<void> {
  if (scroll) await box.scrollIntoViewIfNeeded();
  await expect.poll(async () => {
    const b = await box.boundingBox();
    return b ? b.y >= top - 1 && b.y + b.height <= bottom + 1 : false;
  }).toBe(true);
}

interface Pattern {
  name: string;
  open: (page: Page) => Promise<void>;
  panel: (page: Page) => Locator;
  /** Controls that must stay reachable above the keyboard. */
  actions: (page: Page) => Locator[];
}

const PATTERNS: Pattern[] = [
  {
    name: "unfinished-work backlog import dialog",
    open: async (page) => {
      await page.goto(`${baseUrl()}/unfinished?tab=queue`, { waitUntil: "domcontentloaded" });
      await page.getByTestId("import-github-issue-button").click();
      await expect(page.getByTestId("backlog-queue-import-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("backlog-queue-import-modal"),
    actions: (page) => [page.getByTestId("backlog-queue-import-modal").getByRole("button", { name: /^(cancel|close)$/i })],
  },
  {
    name: "workflow editor form",
    open: async (page) => {
      await page.goto(`${baseUrl()}/workflows`, { waitUntil: "domcontentloaded" });
      await page.getByRole("button", { name: "+ New Workflow" }).click();
      await expect(page.getByRole("dialog", { name: "Workflow editor" })).toBeVisible();
    },
    panel: (page) => page.getByRole("dialog", { name: "Workflow editor" }),
    actions: (page) => [page.getByRole("dialog", { name: "Workflow editor" }).getByRole("button", { name: /^(cancel|close)$/i })],
  },
];

for (const size of SIZES) {
  for (const scheme of SCHEMES) {
    test.describe(`unfinished and workflow modals follow the visual viewport at ${size.name} (${scheme})`, () => {
      test.use({ ...phone, viewport: { width: size.width, height: size.height } });

      test.beforeAll(async ({ request }) => {
        await enableBacklogFeatureFlag(request);
      });

      for (const pattern of PATTERNS) {
        test(`${pattern.name}: inside the visible area, actions above the keyboard`, async ({ page }) => {
          await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
          await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
          await pattern.open(page);
          const panel = pattern.panel(page);
          await expect(panel).toBeVisible();
          await inside(panel, 0, size.height);
          await page.screenshot({ path: test.info().outputPath(`${scheme}-closed.png`) });

          await setVisualViewport(page, size.keyboard);
          await inside(panel, 0, size.height - size.keyboard);
          for (const action of pattern.actions(page)) await inside(action, 0, size.height - size.keyboard, true);
          await page.screenshot({ path: test.info().outputPath(`${scheme}-keyboard.png`) });

          await setVisualViewport(page, size.keyboard, 40);
          await inside(panel, 40, size.height - size.keyboard);
          for (const action of pattern.actions(page)) await inside(action, 40, size.height - size.keyboard, true);
        });
      }
    });
  }
}

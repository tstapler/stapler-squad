// @feature modal-mobile-viewport, backlog:new-item, backlog:dispatch-to-jules, backlog:review-changes-modal
/**
 * The backlog dialogs that moved onto ModalFrame follow the visible area on a phone (soft keyboard emulated through
 * visualViewport, with and without an iOS-style pan): the panel sits inside the visible area and the primary actions
 * stay reachable. Dialogs the isolated server cannot seed (flow drill-down, backlog file browser) are covered by jest.
 */
import { devices, expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";
import { slotTmp } from "./helpers/base-url";
import { BacklogPage } from "./pages/BacklogPage";
import { BacklogItemDetailPage } from "./pages/BacklogItemDetailPage";
import { createBacklogItemDirect, enableBacklogFeatureFlag, seedWorkSessionWithWorktreeDirect, skipPlanningDirect } from "./pages/BacklogMutations";
import { confirmEgressConsentDirect, updateJulesConfigDirect } from "./pages/JulesDispatchPage";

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
  open: (page: Page, request: APIRequestContext) => Promise<void>;
  panel: (page: Page) => Locator;
  /** The first-visit tour is wanted, so it is not pre-dismissed. */
  showsTour?: boolean;
  /** Controls that must stay reachable above the keyboard. */
  actions: (page: Page) => Locator[];
}

async function openBacklog(page: Page): Promise<BacklogPage> {
  const backlog = new BacklogPage(page);
  await backlog.goto();
  return backlog;
}

async function openSeededItem(page: Page, title: string): Promise<void> {
  const backlog = await openBacklog(page);
  await backlog.waitForItemCards();
  await new BacklogItemDetailPage(page).openItemByTitle(title);
}

// "review" items are seeded without a repoPath on purpose. The server's 60s ReconcileStuck tick spawns a review gate for any
// review item that has a repo; on this fixture the gate is blocked and the item moves to in_progress, which unmounts the
// controls under test. Without a repo the gate returns early, and neither dialog needs one.
const PATTERNS: Pattern[] = [
  {
    name: "new backlog item form",
    open: async (page) => {
      await (await openBacklog(page)).openNewItemForm();
    },
    panel: (page) => page.getByTestId("backlog-form-modal"),
    actions: (page) => [page.getByTestId("backlog-form-submit"), page.getByTestId("backlog-form-cancel")],
  },
  {
    name: "backlog tour",
    showsTour: true,
    open: async (page) => {
      await openBacklog(page);
      await expect(page.getByTestId("backlog-tour-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("backlog-tour-modal"),
    actions: (page) => [page.getByRole("button", { name: "Next" }), page.getByRole("button", { name: "Skip tour" })],
  },
  {
    name: "vagueness prompt (after creating a thin item)",
    open: async (page) => {
      const backlog = await openBacklog(page);
      await backlog.openNewItemForm();
      await backlog.fillNewItemForm(`e2e vague ${Date.now()}`, { repoPath: slotTmp("e2e-modal-vague") });
      await backlog.submitNewItemForm();
      await expect(page.getByTestId("vagueness-prompt-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("vagueness-prompt-modal"),
    actions: (page) => [page.getByTestId("vagueness-refine-button"), page.getByTestId("vagueness-proceed-button")],
  },
  {
    name: "bulk delete confirmation",
    open: async (page, request) => {
      await createBacklogItemDirect(request, { title: `e2e bulk ${Date.now()}`, repoPath: slotTmp("e2e-modal-bulk"), acCriteria: ["one"] });
      const backlog = await openBacklog(page);
      await backlog.waitForItemCards();
      await page.getByTestId("backlog-row-checkbox").first().check();
      await page.getByTestId("backlog-bulk-delete-selected").click();
      await expect(page.getByTestId("backlog-bulk-delete-dialog")).toBeVisible();
    },
    panel: (page) => page.getByTestId("backlog-bulk-delete-dialog"),
    actions: (page) => [page.getByTestId("backlog-bulk-delete-confirm"), page.getByRole("button", { name: "Cancel" })],
  },
  {
    name: "Jules dispatch dialog",
    open: async (page, request) => {
      await updateJulesConfigDirect(request, { enabled: true, apiKey: "AIzaSyD-E2E-STUB" });
      const title = `e2e modal jules ${Date.now()}`;
      const repoPath = `${slotTmp("e2e-modal-jules")}-${Date.now()}`;
      const { itemId } = await seedWorkSessionWithWorktreeDirect(request, { title, status: "ready", repoPath });
      await skipPlanningDirect(request, itemId);
      await confirmEgressConsentDirect(request, repoPath);
      await openSeededItem(page, title);
      await page.getByTestId("dispatch-to-jules").click();
      await expect(page.getByTestId("jules-dispatch-dialog")).toBeVisible();
    },
    panel: (page) => page.getByTestId("jules-dispatch-dialog"),
    actions: (page) => [page.getByTestId("jules-dispatch-submit"), page.getByTestId("jules-dispatch-cancel")],
  },
  {
    name: "review changes viewer",
    open: async (page, request) => {
      const title = `e2e modal review ${Date.now()}`;
      await seedWorkSessionWithWorktreeDirect(request, { title, status: "review" });
      await openSeededItem(page, title);
      await page.getByTestId("backlog-review-view-changes").click();
      await expect(page.getByTestId("review-changes-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("review-changes-modal"),
    actions: (page) => [page.getByRole("button", { name: "Close changes viewer" })],
  },
  {
    name: "skip-gate confirmation (alertdialog)",
    open: async (page, request) => {
      const title = `e2e modal gate ${Date.now()}`;
      await seedWorkSessionWithWorktreeDirect(request, { title, status: "review" });
      await openSeededItem(page, title);
      // The link can be clicked before the item detail finishes hydrating, so retry the click until the dialog opens.
      await expect(async () => {
        await page.getByRole("button", { name: /Skip gate and mark done without review/ }).click({ timeout: 2000 });
        await expect(page.getByTestId("skip-gate-confirm-dialog")).toBeVisible({ timeout: 2000 });
      }).toPass({ timeout: 15000 });
    },
    panel: (page) => page.getByTestId("skip-gate-confirm-dialog"),
    actions: (page) => [page.getByRole("button", { name: /Confirm — Skip Gate/ }), page.getByRole("button", { name: "Cancel" })],
  },
];

for (const size of SIZES) {
  for (const scheme of SCHEMES) {
    test.describe(`backlog modals follow the visual viewport at ${size.name} (${scheme})`, () => {
      test.use({ ...phone, viewport: { width: size.width, height: size.height } });

      test.beforeAll(async ({ request }) => {
        await enableBacklogFeatureFlag(request);
      });

      for (const pattern of PATTERNS) {
        test(`${pattern.name}: inside the visible area, actions above the keyboard`, async ({ page, request }) => {
          await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
          // The shared storage state marks the tour seen; only the tour pattern clears that.
          await page.addInitScript((show) => {
            if (show) localStorage.removeItem("stapler-squad:backlog-onboarded");
            else localStorage.setItem("stapler-squad:backlog-onboarded", "true");
          }, pattern.showsTour === true);
          await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
          await pattern.open(page, request);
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

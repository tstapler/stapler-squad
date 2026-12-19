// @feature modal-mobile-viewport, review-queue, ui-modal
/**
 * Every modal pattern follows the visible area on a phone. The soft keyboard is emulated the way Android Chrome behaves:
 * the layout viewport stays full height while visualViewport shrinks (and may pan). Each pattern's real element boxes are
 * checked against the visual viewport: the dialog is inside it and its primary actions are not behind the keyboard.
 * Real IME behaviour stays on the owner device checklist.
 */
import { devices, expect, test, type Locator, type Page } from "@playwright/test";
import { baseUrl } from "./helpers/base-url";
import { ReviewQueuePage } from "./pages/ReviewQueuePage";

const { defaultBrowserType: _browserType, ...phone } = devices["Pixel 7"];
const SIZES = [
  { name: "390x844", width: 390, height: 844, keyboard: 465 },
  { name: "320x568", width: 320, height: 568, keyboard: 280 },
] as const;
const SCHEMES = ["light", "dark"] as const;

/** Overrides visualViewport the way the soft keyboard does; `offsetTop` > 0 is the iOS-style pan. */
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
  await expect.poll(() => page.evaluate(() => document.documentElement.style.getPropertyValue("--vv-top"))).toBe(`${offsetTop}px`);
}

/** `scroll` brings a control inside the panel's own scroller into view first: it must be reachable, not already visible. */
async function inside(box: Locator, top: number, bottom: number, scroll = false): Promise<void> {
  if (scroll) await box.scrollIntoViewIfNeeded();
  // Polled: a panel is still sliding in (translate animation) for a moment after it becomes visible.
  await expect.poll(async () => {
    const b = await box.boundingBox();
    return b ? b.y >= top - 1 && b.y + b.height <= bottom + 1 : false;
  }, { message: "element box is inside the visible area" }).toBe(true);
}

/** A top-aligned panel stays visible inside a stale full-height frame, so check the overlay frame itself. */
async function expectFrame(frame: Locator | undefined, top: number, bottom: number): Promise<void> {
  if (!frame) return;
  await expect.poll(async () => {
    const b = await frame.boundingBox();
    return b ? [Math.round(b.y), Math.round(b.y + b.height)] : null;
  }).toEqual([top, bottom]);
}

interface Pattern {
  name: string;
  open: (page: Page) => Promise<void>;
  panel: (page: Page) => Locator;
  /** The full-screen overlay element, when the panel is top-aligned inside it and so cannot reveal a stale frame itself. */
  frame?: (page: Page) => Locator;
  /** Controls that must stay reachable above the keyboard. */
  actions: (page: Page) => Locator[];
}

/** One history entry with a couple of messages, served for the history page's ConnectRPC calls. */
async function mockHistory(page: Page): Promise<void> {
  const entry = { id: "e1", name: "Fix login", project: "/repo/app", messageCount: 2, model: "claude" };
  const messages = [
    { role: "user", content: "Why does login fail?", timestamp: "2026-12-01T10:00:00Z" },
    { role: "assistant", content: "The token refresh races the redirect.", timestamp: "2026-12-01T10:00:05Z", model: "claude" },
  ];
  await page.route("**/session.v1.SessionService/ListClaudeHistory", (route) => route.fulfill({ json: { entries: [entry], nextPageToken: "" } }));
  await page.route("**/session.v1.SessionService/GetClaudeHistoryDetail", (route) => route.fulfill({ json: { entry } }));
  await page.route("**/session.v1.SessionService/GetClaudeHistoryMessages", (route) => route.fulfill({ json: { messages } }));
}

const ONBOARDED = () => localStorage.setItem("stapler-squad:onboarded", "true");

const PATTERNS: Pattern[] = [
  {
    name: "omnibar (top-aligned overlay with an input)",
    open: async (page) => {
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await page.getByText("New", { exact: true }).first().click();
      await expect(page.getByTestId("omnibar-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("omnibar-modal"),
    frame: (page) => page.getByTestId("omnibar"),
    actions: (page) => [page.getByRole("combobox", { name: /session source input/i })],
  },
  {
    name: "radix Modal (transform-centered, form with footer actions)",
    open: async (page) => {
      await page.goto(`${baseUrl()}/triggers`, { waitUntil: "domcontentloaded" });
      await page.getByTestId("add-trigger-fab").click();
      await expect(page.getByTestId("trigger-form")).toBeVisible();
    },
    panel: (page) => page.getByRole("dialog"),
    actions: (page) => [page.getByTestId("trigger-form-submit")],
  },
  {
    name: "command bar (top-aligned palette)",
    open: async (page) => {
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await page.waitForSelector('body[data-command-bar-ready="true"]');
      await page.keyboard.press("Alt+Semicolon");
      await expect(page.getByTestId("command-bar")).toBeVisible();
    },
    panel: (page) => page.getByTestId("command-bar"),
    frame: (page) => page.getByTestId("command-bar-backdrop"),
    actions: (page) => [page.getByTestId("command-bar-input")],
  },
  {
    name: "bottom sheet (queue filter, anchored to the bottom edge)",
    open: async (page) => {
      const queue = new ReviewQueuePage(page);
      await queue.mockQueue([{ sessionId: "s-stuck", sessionName: "Stuck session" }]);
      await queue.forceDenseFlag(true);
      await queue.open();
      await queue.filterButton().tap();
      await expect(queue.filterSheet()).toBeVisible();
    },
    panel: (page) => page.getByTestId("queue-filter-sheet"),
    actions: (page) => [page.getByRole("button", { name: "Done" })],
  },
  {
    name: "workspace overview (dialog with a scrolling grid body)",
    open: async (page) => {
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await page.getByTestId("window-overview-button").click();
      await expect(page.getByTestId("window-overview")).toBeVisible();
    },
    panel: (page) => page.getByTestId("window-overview"),
    actions: (page) => [page.getByTestId("window-overview").getByRole("button").first()],
  },
  {
    name: "workspace sessions (bottom sheet with a search input)",
    open: async (page) => {
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await page.getByTestId("workspace-sessions-button").click();
      await expect(page.getByTestId("workspace-session-switcher")).toBeVisible();
    },
    panel: (page) => page.getByTestId("workspace-session-switcher"),
    actions: (page) => [page.getByRole("combobox", { name: "Search sessions in this workspace" }), page.getByRole("button", { name: "Close workspace sessions" })],
  },
  {
    name: "keyboard shortcuts overlay (ModalFrame dialog with a search input)",
    open: async (page) => {
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await page.waitForSelector('body[data-command-bar-ready="true"]');
      await page.evaluate(() => window.dispatchEvent(new CustomEvent("stapler-squad:open-shortcuts")));
      await expect(page.getByTestId("keyboard-shortcuts-dialog")).toBeVisible();
    },
    panel: (page) => page.getByTestId("keyboard-shortcuts-dialog"),
    actions: (page) => [page.getByRole("searchbox", { name: "Search keyboard shortcuts" }), page.getByRole("button", { name: "Close", exact: true })],
  },
  {
    name: "onboarding tour (ModalFrame dialog, step footer)",
    open: async (page) => {
      await page.addInitScript(() => localStorage.removeItem("stapler-squad:onboarded"));
      await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
      await expect(page.getByTestId("onboarding-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("onboarding-modal"),
    actions: (page) => [page.getByRole("button", { name: "Next" }), page.getByRole("button", { name: "Skip onboarding" })],
  },
  {
    name: "artifacts filter sheet (ModalFrame bottom sheet)",
    open: async (page) => {
      await page.goto(`${baseUrl()}/artifacts`, { waitUntil: "domcontentloaded" });
      await page.getByTestId("artifacts-filters-button").click();
      await expect(page.getByTestId("artifacts-filter-sheet")).toBeVisible();
    },
    panel: (page) => page.getByTestId("artifacts-filter-sheet"),
    actions: (page) => [page.getByTestId("artifacts-filter-done"), page.getByTestId("artifacts-filter-repo")],
  },
  {
    name: "history resume dialog (ModalFrame dialog with a text input)",
    open: async (page) => {
      await mockHistory(page);
      await page.goto(`${baseUrl()}/history?sessionId=e1`, { waitUntil: "domcontentloaded" });
      await page.getByRole("button", { name: /Resume/ }).first().click();
      await expect(page.getByTestId("history-resume-dialog")).toBeVisible();
    },
    panel: (page) => page.getByTestId("history-resume-dialog"),
    actions: (page) => [page.getByRole("textbox", { name: "Session name" }), page.getByRole("button", { name: /^▶️ Resume$/ })],
  },
  {
    name: "history messages dialog (ModalFrame xl dialog, search + scrolling list)",
    open: async (page) => {
      await mockHistory(page);
      await page.goto(`${baseUrl()}/history?sessionId=e1`, { waitUntil: "domcontentloaded" });
      await page.getByRole("button", { name: /View (all )?messages/i }).first().click();
      await expect(page.getByTestId("history-messages-modal")).toBeVisible();
    },
    panel: (page) => page.getByTestId("history-messages-modal"),
    actions: (page) => [page.getByRole("textbox", { name: "Search in messages..." }), page.getByRole("button", { name: "Close messages dialog" })],
  },
];

for (const size of SIZES) {
  for (const scheme of SCHEMES) {
    test.describe(`modals follow the visual viewport at ${size.name} (${scheme})`, () => {
      test.use({ ...phone, viewport: { width: size.width, height: size.height } });

      for (const pattern of PATTERNS) {
        test(`${pattern.name}: inside the visible area, actions above the keyboard`, async ({ page }) => {
          await page.addInitScript(ONBOARDED);
          await page.addInitScript((theme) => localStorage.setItem("stapler-theme", theme), scheme);
          await pattern.open(page);
          const panel = pattern.panel(page);
          await expect(panel).toBeVisible();
          // ModalFrame panels slide/pop in; measure the settled box, not a frame of the entrance animation.
          await panel.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished.catch(() => undefined))));
          await inside(panel, 0, size.height);
          await page.screenshot({ path: test.info().outputPath(`${scheme}-closed.png`) });

          await setVisualViewport(page, size.keyboard);
          await expectFrame(pattern.frame?.(page), 0, size.height - size.keyboard);
          await inside(panel, 0, size.height - size.keyboard);
          for (const action of pattern.actions(page)) await inside(action, 0, size.height - size.keyboard, true);
          await page.screenshot({ path: test.info().outputPath(`${scheme}-keyboard.png`) });

          await setVisualViewport(page, size.keyboard, 40);
          await expectFrame(pattern.frame?.(page), 40, size.height - size.keyboard);
          await inside(panel, 40, size.height - size.keyboard);
          for (const action of pattern.actions(page)) await inside(action, 40, size.height - size.keyboard, true);
        });
      }
    });
  }
}

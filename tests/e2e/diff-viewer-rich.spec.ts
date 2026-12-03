// @feature session:vcs-diff, session:get-diff
/**
 * E2E coverage for the rich Diff tab: file tree sidebar (filter, collapse, resize, "Viewed"),
 * wrap toggle, syntax + intra-line highlighting, split gutter, hidden-line expansion, and
 * binary/renamed placeholders. GetSessionDiff is fulfilled with a fixed diff, same precedent as
 * vcs-diff-parity.spec.ts (a bash session in /tmp has no git worktree).
 */

import { test, expect, Page } from "@playwright/test";
import { SessionClient } from "./helpers/session-client";
import { baseUrl } from "./helpers/base-url";

const BASE_URL = baseUrl();
const LONG = "const veryLongIdentifier = " + "'segment-of-a-very-long-string-literal' + ".repeat(8) + "'end';";

const DIFF = [
  "diff --git a/src/lib/alpha.ts b/src/lib/alpha.ts",
  "--- a/src/lib/alpha.ts",
  "+++ b/src/lib/alpha.ts",
  "@@ -3,4 +3,4 @@",
  " export const keep = 1;",
  "-const total = compute(a, b);",
  `+const total = compute(a, c); ${LONG}`,
  " export default total;",
  "@@ -40,2 +40,2 @@",
  " function tail() {",
  "-  return 1;",
  "+  return 2;",
  "diff --git a/src/lib/beta.ts b/src/lib/beta.ts",
  "--- a/src/lib/beta.ts",
  "+++ b/src/lib/beta.ts",
  "@@ -1,1 +1,1 @@",
  "-let b = 1;",
  "+let b = 2;",
  "diff --git a/docs/guide.md b/docs/guide.md",
  "new file mode 100644",
  "--- /dev/null",
  "+++ b/docs/guide.md",
  "@@ -0,0 +1,1 @@",
  "+# Guide",
  "diff --git a/assets/logo.png b/assets/logo.png",
  "index 1111111..2222222 100644",
  "Binary files a/assets/logo.png and b/assets/logo.png differ",
  "diff --git a/old/name.ts b/new/name.ts",
  "similarity index 100%",
  "rename from old/name.ts",
  "rename to new/name.ts",
  "",
].join("\n");

async function mockDiff(page: Page) {
  await page.route("**/api/session.v1.SessionService/GetSessionDiff", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ diffStats: { added: 6, removed: 4, content: DIFF } }),
    }),
  );
}

async function openDiff(page: Page, title: string) {
  await page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
  await page.goto(BASE_URL, { waitUntil: "domcontentloaded" });
  const card = page.locator('[data-testid="session-card"], [data-testid="session-row"]').filter({ hasText: title });
  await expect(card).toBeVisible({ timeout: 10000 });
  await card.click();
  await page.getByRole("tab", { name: "Diff" }).click();
  await expect(page.getByTestId("diff-sidebar")).toBeVisible();
}

test.describe("diff-viewer-rich", () => {
  let title: string;

  test.beforeEach(async ({ page }) => {
    title = `e2e-rich-diff-${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
    await new SessionClient(BASE_URL).createSession({ title, path: "/tmp", program: "bash" });
    await mockDiff(page);
  });

  test("sidebar groups files by directory, filters, and marks status", async ({ page }) => {
    await openDiff(page, title);
    await expect(page.getByTestId("diff-tree-dir").filter({ hasText: "src/lib" })).toBeVisible();
    await expect(page.getByTestId("diff-tree-file")).toHaveCount(5);
    await expect(page.getByTestId("diff-status-added").first()).toBeVisible();
    await expect(page.getByTestId("diff-status-renamed").first()).toBeVisible();

    await page.getByTestId("diff-sidebar-filter").fill("beta");
    await expect(page.getByTestId("diff-tree-file")).toHaveCount(1);
    await page.getByTestId("diff-sidebar-filter").fill("zzz-nothing");
    await expect(page.getByTestId("diff-tree-empty")).toBeVisible();
  });

  test("sidebar collapses via button and keyboard, and its width survives a reload", async ({ page }) => {
    await openDiff(page, title);
    await page.getByTestId("diff-sidebar-toggle").click();
    await expect(page.getByTestId("diff-sidebar")).toHaveCount(0);
    await page.getByTestId("diff-pane").focus();
    await page.keyboard.press("b");
    await expect(page.getByTestId("diff-sidebar")).toBeVisible();

    const before = await page.getByTestId("diff-sidebar").evaluate((el) => el.getBoundingClientRect().width);
    const sep = page.getByRole("separator", { name: "Resize file sidebar" });
    await sep.focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    const widened = await page.getByTestId("diff-sidebar").evaluate((el) => el.getBoundingClientRect().width);

    expect(widened).toBeGreaterThan(before);
    await openDiff(page, title); // fresh navigation: localStorage is the only carry-over
    const after = await page.getByTestId("diff-sidebar").evaluate((el) => el.getBoundingClientRect().width);
    expect(Math.round(after)).toBe(Math.round(widened));
  });

  test("Viewed checkboxes drive the progress counter and fold the file", async ({ page }) => {
    await openDiff(page, title);
    const progress = page.getByTestId("diff-viewed-progress");
    await expect(progress).toHaveText("0 / 5 files viewed");
    await page.getByTestId("diff-file-viewed").first().check();
    await expect(progress).toHaveText("1 / 5 files viewed");
    await expect(page.getByTestId("diff-file").first().getByTestId("diff-line")).toHaveCount(0);
  });

  test("wrap toggle keeps one line number per logical line and persists", async ({ page }) => {
    await openDiff(page, title);
    const firstFile = page.getByTestId("diff-file").first();
    await expect(firstFile.getByTestId("diff-line")).toHaveCount(7);
    const longLine = firstFile.getByTestId("diff-line").filter({ hasText: "segment-of-a-very-long" });

    const wrappedHeight = await longLine.evaluate((el) => (el.children[3] as HTMLElement).getBoundingClientRect().height);
    await page.getByTestId("diff-settings").click();
    await page.getByTestId("diff-setting-wrap").click();
    const unwrappedHeight = await longLine.evaluate((el) => (el.children[3] as HTMLElement).getBoundingClientRect().height);
    expect(wrappedHeight).toBeGreaterThan(unwrappedHeight);
    await expect(firstFile.getByTestId("diff-line")).toHaveCount(7); // still one row (one number pair) per logical line

    await openDiff(page, title);
    await page.getByTestId("diff-settings").click();
    await expect(page.getByTestId("diff-setting-wrap")).toHaveAttribute("aria-checked", "false");
  });

  test("highlights syntax tokens and the changed word in both modes", async ({ page }) => {
    await openDiff(page, title);
    const firstFile = page.getByTestId("diff-file").first();
    await expect(firstFile.locator('[data-token="keyword"]').first()).toBeVisible();
    await expect(firstFile.locator('[data-intraline="true"]').first()).toHaveText("b");

    await page.getByTestId("diff-mode-split").click();
    await expect(page.getByTestId("diff-split-grid").first()).toBeVisible();
    await expect(page.getByTestId("diff-file").first().locator('[data-intraline="true"]').first()).toHaveText("b");
    await expect(page.getByTestId("diff-file").first().locator('[data-token="keyword"]').first()).toBeVisible();
  });

  test("binary and rename-only files show placeholders, not broken renders", async ({ page }) => {
    await openDiff(page, title);
    await expect(page.getByTestId("diff-file-placeholder").filter({ hasText: "Binary file not shown" })).toBeVisible();
    await expect(page.getByTestId("diff-file-placeholder").filter({ hasText: "Renamed (100% similar)" })).toBeVisible();
  });

  test("difference counter and hidden-line expander", async ({ page }) => {
    await openDiff(page, title);
    await expect(page.getByTestId("diff-difference-count")).toHaveText("4 differences");
    await expect(page.getByTestId("diff-expand-hidden").first()).toContainText("hidden lines");
    await page.getByTestId("diff-pane").focus();
    await page.keyboard.press("j");
    await expect(page.getByTestId("diff-hunk-counter")).toHaveText("1/4");
    await page.keyboard.press("k");
    await expect(page.getByTestId("diff-hunk-counter")).toHaveText("4/4");
  });
});

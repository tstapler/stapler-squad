// @feature ui:bottom-nav
import { test, expect } from "@playwright/test";
import { baseUrl } from "./helpers/base-url";

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

test("More sheet buttons should look like its link rows, not native buttons", async ({ page }) => {
  await page.goto(baseUrl(), { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "More navigation options" }).tap();
  const sheet = page.getByRole("navigation", { name: "More navigation" });
  const linkRow = sheet.getByRole("link", { name: "Settings" });

  for (const name of [/^Notifications \(/, /^Switch to (left|right)-handed$/]) {
    const button = sheet.getByRole("button", { name });
    await button.scrollIntoViewIfNeeded();
    await expect(button).toBeInViewport();
    await expect(button).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    await expect(button).toHaveCSS("border-top-style", "none");
    expect((await button.boundingBox())?.width).toBe((await linkRow.boundingBox())?.width);
  }
});

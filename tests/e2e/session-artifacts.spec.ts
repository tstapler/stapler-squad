// @feature session:artifacts
import { test, expect } from "@playwright/test";

test.describe("session-artifacts", () => {
  test("T-E2E-ARTIFACTS-001 Artifacts tab visible in session detail", async ({
    page,
  }) => {
    await page.goto("/");

    // Navigate to first available session — skip test if none present.
    // getByRole("listitem") would hit the side navigation first.
    const firstSession = page.getByTestId("session-row").first();
    await expect(firstSession).toBeVisible({ timeout: 10000 });
    await firstSession.click();

    // Click Artifacts tab
    await page.getByRole("tab", { name: "Artifacts" }).click();

    // Assert panel is present (any of the panel's sub-states)
    await expect(
      page.getByText(
        /no linked transcript yet|does not produce a transcript|Scanning transcript|No artifacts found|Pull Requests|Commits|External URLs/
      )
    ).toBeVisible();
  });
});

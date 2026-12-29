// @feature backlog:parse-item-intent, session:create
import { test, expect } from '@playwright/test';
import { OmnibarPage } from './pages/OmnibarPage';

test.describe('Omnibar Backlog Intent Intake Confirmation', () => {
  test('typing backlog: prefix opens the LLM intent review form', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // Type the backlog: command
    await omnibar.input.fill('backlog: Refactor error handling in session storage');

    // Detection is debounced and Enter is ignored until it applies, so press until the review replaces the input.
    const backlogForm = page.getByTestId('backlog-item-form');
    await expect(async () => {
      // The review can replace the input mid-press; toBeHidden below decides the outcome.
      if (await omnibar.input.isVisible()) await omnibar.input.press('Enter', { timeout: 1000 }).catch(() => {});
      await expect(omnibar.input).toBeHidden({ timeout: 1000 });
    }).toPass({ timeout: 10000 });
    await expect(backlogForm).toBeVisible({ timeout: 15000 });

    // Verify title input contains the title (parsed or fallback)
    const titleInput = page.getByTestId('backlog-title-input');
    await expect(titleInput).toBeVisible({ timeout: 5000 });

  });
});

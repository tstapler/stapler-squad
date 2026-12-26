import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: session-create-new-worktree — mapped from @feature annotation
const _features = [
  // FEATURE_CATALOG['session-create-new-worktree'], // TODO: add to catalog
  FEATURE_CATALOG['session-create'],
] as const;
import { test, expect } from '@playwright/test';
import { OmnibarPage } from './pages/OmnibarPage';

test.describe('new worktree session creation', () => {
  test('new worktree is the default selection', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    await expect(omnibar.typeRadio('new_worktree')).toHaveAttribute('aria-checked', 'true');
  });

  test('shows use-title-as-branch checkbox for new worktree mode', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // new_worktree is already selected by default
    await expect(page.getByText(/Use session name as branch name/i)).toBeVisible();
    // Checkbox should be checked by default
    await expect(page.locator('input[type="checkbox"]').filter({ hasText: /branch/i })).not.toBeVisible();
    // Find it by its sibling text
    const checkbox = page.locator('label').filter({ hasText: /Use session name as branch name/i }).locator('input[type="checkbox"]');
    await expect(checkbox).toBeChecked();
  });

  test('branch field is read-only while use-title-as-branch is checked', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    await page.getByRole('textbox', { name: /^Session Name/ }).fill('my-feature');
    const branchInput = page.getByLabel(/Git Branch/i);
    await expect(branchInput).toBeVisible();
    await expect(branchInput).toBeDisabled();
    // Placeholder shows the session name
    await expect(branchInput).toHaveValue('my-feature');
  });

  test('branch field becomes editable when use-title-as-branch is unchecked', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    const checkbox = page.locator('label').filter({ hasText: /Use session name as branch name/i }).locator('input[type="checkbox"]');
    await checkbox.uncheck();

    const branchInput = page.getByLabel(/Git Branch/i);
    await expect(branchInput).toBeEnabled();
    await branchInput.fill('feature/my-branch');
    await expect(branchInput).toHaveValue('feature/my-branch');
  });

  test('sends new worktree type with branch in payload', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // Type a local path — triggers detection and auto-fills session name (used as branch)
    await page.locator('input[aria-label="Session source input"]').fill('/tmp');
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });

    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST'
    );
    await omnibar.submitButton.click();

    const request = await requestPromise;
    const body = request.postDataJSON();
    // sessionType 2 = SESSION_TYPE_NEW_WORKTREE or its string form
    const st = body.sessionType;
    expect(st === 2 || st === 'SESSION_TYPE_NEW_WORKTREE').toBe(true);
    expect(body.path).toBeTruthy();
    // Branch is set (from session name via useTitleAsBranch)
    expect(body.branch).toBeTruthy();
    expect(body.oneOff).toBeFalsy();
  });
});

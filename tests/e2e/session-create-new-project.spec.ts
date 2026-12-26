import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: session-create-new-project — mapped from @feature annotation
const _features = [
  FEATURE_CATALOG['session-create'],
] as const;
import * as fs from 'fs';
import { test, expect } from '@playwright/test';
import { OmnibarPage } from './pages/OmnibarPage';
import { baseUrl, slotTmp } from './helpers/base-url';

const BASE_URL = baseUrl();

// The confirmation overlay uses role="dialog" aria-labelledby="path-confirm-title"
// Use the accessible name to distinguish it from the omnibar's own dialog wrapper.
const pathConfirmDialog = (page: import('@playwright/test').Page) =>
  page.getByRole('dialog', { name: 'Create directory?' });

test.describe('new project session creation', () => {
  test('T-E2E-NP-001: New Project radio button is visible in creation panel', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.revealType('new_project');
    await expect(omnibar.typeRadio('new_project')).toBeVisible();
  });

  test('T-E2E-NP-002: selecting New Project shows parent dir and project name fields', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');
    await expect(omnibar.typeRadio('new_project')).toHaveAttribute('aria-checked', 'true');

    await expect(page.getByLabel('Parent Directory *')).toBeVisible();
    await expect(page.getByLabel('Project Name *')).toBeVisible();
  });

  test('T-E2E-NP-003: path preview updates as user types parent dir and project name', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');

    await page.getByLabel('Parent Directory *').fill('~/Projects');
    await page.getByLabel('Project Name *').fill('my-e2e-project');

    await expect(page.getByText('~/Projects/my-e2e-project')).toBeVisible({ timeout: 2000 });
  });

  test('T-E2E-NP-004: submit is disabled until both parent dir and project name are filled', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');
    await page.getByRole('textbox', { name: /^Session Name/ }).fill('test-project');

    // Neither field filled — submit disabled
    await expect(omnibar.submitButton).toBeDisabled();

    // Only parent dir filled — still disabled
    await page.getByLabel('Parent Directory *').fill('~/Projects');
    await expect(omnibar.submitButton).toBeDisabled();

    // Both filled — enabled
    await page.getByLabel('Project Name *').fill('my-project');
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 2000 });
  });

  test('T-E2E-NP-005: "Open as" radio group defaults to New Worktree', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');

    // The "Open as" radio group should show New Worktree selected by default
    const newWorktreeOption = page.getByRole('radio', { name: 'New Worktree' });
    await expect(newWorktreeOption).toHaveAttribute('aria-checked', 'true');
  });

  test('T-E2E-NP-006: switching "Open as" to Directory hides branch field', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');

    // Branch field visible by default (New Worktree is default open-as)
    await expect(page.getByLabel(/Git Branch/i)).toBeVisible({ timeout: 3000 });

    // Switch to Directory
    await page.getByRole('radio', { name: 'Directory' }).click();

    // Branch field hidden
    await expect(page.getByLabel(/Git Branch/i)).not.toBeVisible();
  });

  test('T-E2E-NP-007: valid new project form sends correct RPC payload', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');

    await page.getByRole('textbox', { name: /^Session Name/ }).fill('e2e-new-project');
    await page.getByLabel('Parent Directory *').fill(slotTmp('e2e-projects'));
    await page.getByLabel('Project Name *').fill('test-repo');

    // Switch to Directory mode (simpler — no branch required)
    await page.getByRole('radio', { name: 'Directory' }).click();

    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });

    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST'
    );

    await omnibar.submitButton.click();

    const request = await requestPromise;
    const body = request.postDataJSON();

    expect(body.sessionType).toBe('SESSION_TYPE_NEW_PROJECT');
    expect(body.path).toBe(`${slotTmp('e2e-projects')}/test-repo`);
    expect(body.oneOff).toBeFalsy();
  });

  test('T-E2E-NP-008: hides the path detection input when New Project is selected', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('new_project');

    // Working Directory field hidden for new_project mode
    await expect(page.getByLabel('Working Directory')).not.toBeVisible();
  });
});

test.describe('directory mode path confirmation', () => {
  /** A path that does not exist: unique per project, and removed in case a previous run created it. */
  const missingDir = (name: string) => {
    const dir = slotTmp(`missing-${name}-${test.info().project.name}`);
    fs.rmSync(dir, { recursive: true, force: true });
    return dir;
  };

  // The dialog is the fallback for a submit that reaches the server before the client knows the path is
  // missing. Once ListPathCompletions answers, the omnibar shows its inline "create repository" card and
  // disables submit instead, so the request is left pending to keep that race from deciding the test.
  test.beforeEach(async ({ page }) => {
    await page.route('**/session.v1.SessionService/ListPathCompletions', () => {});
  });

  test('T-E2E-NP-009: shows confirmation dialog when directory path does not exist', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    // Fill in a path that definitely doesn't exist
    await page.locator('input[aria-label="Session source input"]').fill(missingDir('xyz'));
    await page.getByRole('textbox', { name: /^Session Name/ }).fill('e2e-dir-confirm');

    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });
    await omnibar.submitButton.click();

    // Confirmation overlay must appear — identified by its accessible name, not generic dialog role
    await expect(pathConfirmDialog(page)).toBeVisible({ timeout: 5000 });
    await expect(page.getByText(/does not exist/i)).toBeVisible();
    await expect(page.getByRole('button', { name: /create|confirm/i })).toBeVisible();
    await expect(page.getByRole('button', { name: /cancel/i })).toBeVisible();
  });

  test('T-E2E-NP-010: cancelling the confirmation dialog closes it without creating session', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    await page.locator('input[aria-label="Session source input"]').fill(missingDir('abc'));
    await page.getByRole('textbox', { name: /^Session Name/ }).fill('e2e-dir-cancel');

    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });
    await omnibar.submitButton.click();
    await expect(pathConfirmDialog(page)).toBeVisible({ timeout: 5000 });

    await page.getByRole('button', { name: /cancel/i }).click();
    await expect(pathConfirmDialog(page)).not.toBeVisible({ timeout: 3000 });

    // Creation panel should still be open (user can correct the path)
    await expect(omnibar.typeGroup).toBeVisible();
  });

  test('T-E2E-NP-011: confirming sends request with createIfMissing=true', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    await page.locator('input[aria-label="Session source input"]').fill(missingDir('def'));
    await page.getByRole('textbox', { name: /^Session Name/ }).fill(`e2e-dir-confirm-create-${test.info().project.name}`);

    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });
    await omnibar.submitButton.click();

    // Wait for the confirmation dialog to appear before setting up the request intercept.
    // This ensures we capture the retried request (with createIfMissing=true) rather than
    // the initial request that returns CodeNotFound.
    await expect(pathConfirmDialog(page)).toBeVisible({ timeout: 5000 });

    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST',
      { timeout: 10000 }
    );

    await page.getByRole('button', { name: /create|confirm/i }).click();

    const request = await requestPromise;
    const body = request.postDataJSON();
    expect(body.createIfMissing).toBe(true);
  });
});

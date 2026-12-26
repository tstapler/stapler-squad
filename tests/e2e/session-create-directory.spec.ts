import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
const _features = [FEATURE_CATALOG['session-create']] as const;
import { test, expect } from '@playwright/test';
import { OmnibarPage } from './pages/OmnibarPage';

test.describe('directory session creation', () => {
  test('directory type is selectable', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');
    await expect(omnibar.typeRadio('directory')).toHaveAttribute('aria-checked', 'true');
  });

  test('hides branch controls when directory is selected', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    await expect(page.getByLabel(/Git Branch/i)).not.toBeVisible();
    await expect(page.getByText(/Use session name as branch/i)).not.toBeVisible();
  });

  test('shows working directory field for directory mode', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    await expect(page.getByLabel('Working Directory')).toBeVisible();
    await expect(page.getByPlaceholder('src/api (optional)')).toBeVisible();
  });

  test('submit is disabled without a path', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    // Main input is empty — submit must be disabled regardless of session name
    await page.getByRole('textbox', { name: /^Session Name/ }).fill('my-dir-session');
    await expect(omnibar.submitButton).toBeDisabled();
  });

  test('sends directory session type in payload', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');

    // Type a local path — triggers LocalPath detection and auto-fills session name
    await page.locator('input[aria-label="Session source input"]').fill('/tmp');

    // Wait until detection enables the submit button (avoids arbitrary sleep)
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });

    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST'
    );
    await omnibar.submitButton.click();

    const request = await requestPromise;
    const body = request.postDataJSON();
    expect(body.sessionType).toBe('SESSION_TYPE_DIRECTORY');
    expect(body.oneOff).toBeFalsy();
    expect(body.path).toBeTruthy();
  });

  // AC2: CreateSession must carry a bounded client-side timeout so a stalled
  // backend can't leave the Create button grayed out forever. ConnectRPC
  // encodes timeoutMs as the "Connect-Timeout-Ms" request header — asserting
  // on the header lets this test verify the wiring without waiting out a
  // real multi-minute timeout.
  test('CreateSession request carries a bounded Connect-Timeout-Ms header', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');
    await page.locator('input[aria-label="Session source input"]').fill('/tmp');
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });

    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST'
    );
    await omnibar.submitButton.click();

    const request = await requestPromise;
    const timeoutHeader = request.headers()['connect-timeout-ms'];
    expect(timeoutHeader).toBeTruthy();
    const timeoutMs = Number(timeoutHeader);
    expect(timeoutMs).toBeGreaterThan(0);
    // Must not be so large it's effectively unbounded, and must be well above
    // the debounce/render noise floor.
    expect(timeoutMs).toBeGreaterThan(60_000);
    expect(timeoutMs).toBeLessThan(10 * 60_000);
  });

  // AC2: if CreateSession never responds, the Create button must re-enable
  // with an error rather than staying grayed out forever. We can't wait out
  // the real ~160s client timeout in a test, so this simulates the timeout
  // by aborting the intercepted request quickly — exercising the exact same
  // rejection→catch→setIsSubmitting(false) path the real timeout triggers.
  test('Create button recovers when CreateSession fails instead of staying grayed out', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();
    await omnibar.selectType('directory');
    await page.locator('input[aria-label="Session source input"]').fill('/tmp');
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 3000 });

    // Held until the pending state has been observed, so the abort cannot outrun it.
    let failRequest = () => {};
    const held = new Promise<void>((resolve) => { failRequest = resolve; });
    await page.route('**/session.v1.SessionService/CreateSession', async (route) => {
      await held;
      await route.abort('timedout');
    });

    await omnibar.submitButton.click();
    await expect(omnibar.submitButton).toHaveText('Creating...');
    failRequest();

    // Once the (simulated) timeout fires, the button must re-enable — not
    // stay grayed out indefinitely.
    await expect(omnibar.submitButton).toBeEnabled({ timeout: 10_000 });
  });
});

// @feature auth:sign-in-steps, auth:sign-in-command, auth:header-indicator, auth:more-sheet-row
/**
 * ADR-005: the real served /login against a real /auth/status, on an isolated opt-in server whose
 * config.json has require_local_auth. Reaches that server through its TestServer object, not
 * baseUrl() (see helpers/local-sign-in.ts).
 */
import { test, expect } from '@playwright/test';
import type { TestServer } from './helpers/test-server';
import { dismissTours, signInLink, signInThroughLink, startTokenModeServer } from './helpers/local-sign-in';

const SERVER_BOOT_TIMEOUT_MS = 240_000;
const TEST_TIMEOUT_MS = 120_000;
const FIRST_PAINT_TIMEOUT_MS = 15_000;

test.describe('token mode (require_local_auth)', () => {
  test.describe.configure({ mode: 'serial', timeout: TEST_TIMEOUT_MS });

  let server: TestServer;

  test.beforeAll(async () => {
    test.setTimeout(SERVER_BOOT_TIMEOUT_MS);
    server = await startTokenModeServer('token-mode');
  });

  test.afterAll(async () => {
    await server?.stop();
  });

  test.beforeEach(async ({ context }) => {
    await dismissTours(context);
  });

  test('tokenMode_should_Return401ForAnonymousPing_When_TestModeServerHasRequireLocalAuth', async () => {
    const response = await fetch(`${server.getBaseUrl()}/api/ping`);
    expect(response.status).toBe(401);
  });

  test('tokenMode_should_ShowCommandAndNoPasskeyButton_When_AnonymousVisitorOpensLogin', async ({ page }) => {
    await page.goto(`${server.getBaseUrl()}/login`);
    await expect(page.getByRole('heading', { name: 'Sign in to Stapler Squad' })).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await expect(page.getByTestId('signin-command')).toContainText('work ssh');
    await expect(page.getByTestId('phone-hint')).toBeVisible();
    await expect(page.getByRole('button', { name: /passkey/i })).toHaveCount(0);
  });

  test('tokenMode_should_RunFullJourneyOnIsolatedServer_When_OptInRequireLocalAuth', async ({ page }) => {
    // Phone width: the More-sheet row is the sign-out surface the live shell mounts.
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(`${server.getBaseUrl()}/login`);
    await expect(page.getByTestId('signin-command')).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });

    await signInThroughLink(page, server);
    await expect(page).not.toHaveURL(/\/login/);
    await page.getByRole('button', { name: 'More navigation options' }).click();
    await expect(page.getByTestId('more-auth-row')).toContainText('Signed in (link)');
    await page.getByTestId('more-signout').click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
    await expect(page.getByTestId('signin-command')).toBeVisible();
    await expect(page.getByRole('button', { name: /passkey/i })).toHaveCount(0);

    await page.reload();
    await expect(page).toHaveURL(/\/login/);
    await expect(page.getByTestId('signin-command')).toBeVisible();
    expect((await fetch(`${server.getBaseUrl()}/api/ping`)).status).toBe(401);
  });

  test('tokenMode_should_ShowChipAndSignOut_When_DesktopSignedInByLink', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByRole('button', { name: /^Signed in with sign-in link, expires in .* Open account menu/ });
    await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await chip.click();
    const menu = page.getByRole('group', { name: 'Session', exact: true });
    await expect(menu).toContainText('Method: Sign-in link');
    await menu.getByRole('button', { name: 'Sign out' }).click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
  });

  test('tokenMode_should_ReachSignOutInTwoTaps_When_PhoneViewport', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await signInThroughLink(page, server);
    const more = page.getByRole('button', { name: 'More navigation options' });
    await expect(more).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await more.click();
    await expect(page.getByTestId('more-auth-row')).toContainText('Signed in (link)');
    await page.getByTestId('more-signout').click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
  });

  test('tokenMode_should_ReturnToLoginWithNotice_When_LinkIsReused', async ({ page, browser }) => {
    const link = await signInLink(server);
    await page.goto(link);
    await expect(page).not.toHaveURL(/\/login/, { timeout: FIRST_PAINT_TIMEOUT_MS });
    const other = await browser.newContext();
    try {
      const second = await other.newPage();
      await second.goto(link);
      await expect(second).toHaveURL(/\/login\?error=invalid_code/);
      await expect(second.getByRole('alert').filter({ hasText: 'expired or was already used' })).toBeVisible();
    } finally {
      await other.close();
    }
  });
});

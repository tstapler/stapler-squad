// @feature auth:passkey-proxy-register, auth:passkey-proxy-login
/**
 * Passkey journey on a trusted-proxy-shaped origin with a CDP virtual authenticator (plan Task 2.4.1a).
 *
 * The harness has no TLS terminator on a port-less host, so the secure origin `https://app.example.test`
 * is fabricated: page.route answers every request for that origin by forwarding it to the token-mode
 * server with the proxy's Host and X-Forwarded-Proto. WebAuthn then sees the same origin and RP ID a real
 * proxy would give it; only the proxy's own Host and TLS behavior stays an owner check.
 */
import { test, expect } from '@playwright/test';
import type { BrowserContext, Page } from '@playwright/test';
import type { TestServer } from './helpers/test-server';
import { dismissTours, mintSignInCode, startTokenModeServer } from './helpers/local-sign-in';

const PROXY_HOST = 'app.example.test';
const PROXY_ORIGIN = `https://${PROXY_HOST}`;
const SERVER_BOOT_TIMEOUT_MS = 240_000;
const TEST_TIMEOUT_MS = 120_000;
const FIRST_PAINT_TIMEOUT_MS = 15_000;

/** Serves PROXY_ORIGIN from `server`, the way a Host-preserving TLS proxy would. */
async function routeProxyOrigin(context: BrowserContext, server: TestServer): Promise<void> {
  await context.route(`${PROXY_ORIGIN}/**`, async (route) => {
    const url = new URL(route.request().url());
    const response = await route.fetch({
      url: `${server.getBaseUrl()}${url.pathname}${url.search}`,
      headers: { ...route.request().headers(), host: PROXY_HOST, 'x-forwarded-proto': 'https' },
      maxRedirects: 0,
    });
    const location = response.headers()['location'];
    if (response.status() >= 300 && response.status() < 400 && location) {
      // Chromium follows a fulfilled redirect on its own network stack, bypassing this route (the fake host
      // has no DNS), so the redirect becomes a 200 that navigates client-side and keeps Set-Cookie.
      await route.fulfill({
        status: 200,
        headers: { ...response.headers(), 'content-encoding': 'identity', 'content-type': 'text/html', location: '' },
        body: `<script>location.replace(${JSON.stringify(location)})</script>`,
      });
      return;
    }
    await route.fulfill({ response });
  });
}

/** Stops the route before the context closes, so in-flight asset requests do not error the teardown. */
async function stopRouting(context: BrowserContext): Promise<void> {
  await context.unrouteAll({ behavior: 'ignoreErrors' });
}

async function addVirtualAuthenticator(context: BrowserContext, page: Page): Promise<void> {
  const cdp = await context.newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}

test.describe('passkeys on the proxy origin (passkey_proxy_enabled)', () => {
  // retries: 0 because the server keeps the registered passkey, so a retry would add a second one and break the single-row assertion.
  test.describe.configure({ mode: 'serial', timeout: TEST_TIMEOUT_MS, retries: 0 });

  let server: TestServer;

  test.beforeAll(async () => {
    test.setTimeout(SERVER_BOOT_TIMEOUT_MS);
    server = await startTokenModeServer('passkey-proxy', PROXY_HOST);
  });

  test.afterAll(async () => {
    await server?.stop();
  });

  test('passkeyProxy_should_RegisterThenSignInWithPasskey_When_VirtualAuthenticator', async ({ page, context }) => {
    try {
      await dismissTours(context);
      await routeProxyOrigin(context, server);
      await addVirtualAuthenticator(context, page);
      await page.setViewportSize({ width: 1280, height: 800 });

      await page.goto(`${PROXY_ORIGIN}/login`);
      // No passkey is stored yet, so only the command is offered (has_credentials is false).
      await expect(page.getByTestId('signin-command')).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
      await expect(page.getByRole('button', { name: 'Sign in with passkey' })).toHaveCount(0);

      await page.goto(`${PROXY_ORIGIN}/auth/local-login?code=${await mintSignInCode(server)}`);
      await expect(page).not.toHaveURL(/\/login/, { timeout: FIRST_PAINT_TIMEOUT_MS });

      await page.goto(`${PROXY_ORIGIN}/account`);
      await page.getByRole('button', { name: `Add a passkey for ${PROXY_HOST}` }).click();
      await page.getByRole('button', { name: 'Add passkey' }).click();
      await expect(page.getByText(`Passkey added for ${PROXY_HOST}.`)).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
      await expect(page.getByTestId('credential-address')).toHaveText(PROXY_HOST);

      const chip = page.getByRole('button', { name: /^Signed in with sign-in link, expires in .* Open account menu/ });
      await chip.click();
      await page.getByRole('group', { name: 'Session', exact: true }).getByRole('button', { name: 'Sign out' }).click();
      await expect(page).toHaveURL(/\/login\?reason=signed_out/);

      await page.getByRole('button', { name: 'Sign in with passkey' }).click();
      await expect(page).not.toHaveURL(/\/login/, { timeout: FIRST_PAINT_TIMEOUT_MS });
      await expect(page.getByRole('button', { name: /^Signed in with passkey, expires in .* Open account menu/i })).toBeVisible({
        timeout: FIRST_PAINT_TIMEOUT_MS,
      });
    } finally {
      await stopRouting(context);
    }
  });
});

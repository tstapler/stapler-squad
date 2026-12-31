import * as fs from 'fs';
import * as path from 'path';
import type { APIRequestContext, BrowserContext, Page } from '@playwright/test';
import { TestServer } from './test-server';
import { baseUrl, testDir } from './base-url';

// Copied from web-app/src/components/onboarding/useOnboarding.ts (ONBOARDED_KEY) and
// web-app/src/components/backlog/useBacklogTour.ts (BACKLOG_ONBOARDED_KEY); a jest drift guard in
// web-app/src/components/onboarding/__tests__/e2eTourKeys.test.ts fails if they diverge.
const ONBOARDED_KEY = 'stapler-squad:onboarded';
const BACKLOG_ONBOARDED_KEY = 'stapler-squad:backlog-onboarded';

/**
 * Sign-in for a token-mode (`requireLocalAuth`) e2e server, the same way a person does it: the local
 * token header file mints a single-use code, the browser exchanges the code for a session cookie.
 *
 * Sanctioned exception to the pool URL rule (ADR-005): the pool server run by global-setup is not in
 * token mode, so callers reach their own opt-in server through its TestServer object (getBaseUrl()),
 * never through baseUrl() or the raw TEST_SERVER_URL/BASE_URL env vars.
 */
export async function mintSignInCode(server: TestServer): Promise<string> {
  const header = (await fs.promises.readFile(server.getLocalTokenHeaderPath(), 'utf8')).trim();
  const separator = header.indexOf(':');
  const headerName = header.slice(0, separator).trim();
  if (headerName !== 'Authorization') throw new Error(`local token header file names "${headerName}", expected "Authorization"`);
  const response = await fetch(`${server.getBaseUrl()}/auth/local-login/code`, {
    method: 'POST',
    headers: { [headerName]: header.slice(separator + 1).trim() },
  });
  if (!response.ok) throw new Error(`mint sign-in code failed: ${response.status}`);
  const { code } = (await response.json()) as { code: string };
  return code;
}

/**
 * Sign-in link for this worker's pool server. That server needs no login, but owner-only actions
 * (waive a criterion, decide a plan) still need a signed-in browser.
 */
export async function ownerSignInLink(): Promise<string> {
  const dir = testDir();
  if (!dir) throw new Error('owner sign-in needs the pool server test dir (TEST_SERVER_TESTDIR)');
  const header = (await fs.promises.readFile(path.join(dir, 'auth', 'local-api-token.header'), 'utf8')).trim();
  const token = header.slice(header.indexOf(':') + 1).trim();
  const response = await fetch(`${baseUrl()}/auth/local-login/code`, { method: 'POST', headers: { Authorization: token } });
  if (!response.ok) throw new Error(`mint sign-in code failed: ${response.status}`);
  const { code } = (await response.json()) as { code: string };
  return `${baseUrl()}/auth/local-login?code=${code}`;
}

/** Signs `request`'s cookie jar in as the owner on the pool server. */
export async function signInRequestAsOwner(request: APIRequestContext): Promise<void> {
  const response = await request.get(await ownerSignInLink());
  if (!response.ok()) throw new Error(`owner sign-in failed: ${response.status()}`);
}

/** Signs `context` in as the owner on the pool server, so owner-only actions are accepted. */
export async function signInAsOwner(context: BrowserContext): Promise<void> {
  await signInRequestAsOwner(context.request);
}

/** Absolute sign-in link for a freshly minted code, as the printed command would show it. */
export async function signInLink(server: TestServer): Promise<string> {
  return `${server.getBaseUrl()}/auth/local-login?code=${await mintSignInCode(server)}`;
}

/** Mints a code and opens the link in `page`; the server answers 302 with a session cookie. */
export async function signInThroughLink(page: Page, server: TestServer): Promise<void> {
  await page.goto(await signInLink(server));
}

/** Pre-dismisses the first-visit tours for an opt-in server's origin (the config's storageState only covers the pool origin). */
export async function dismissTours(context: BrowserContext): Promise<void> {
  await context.addInitScript(
    ([onboarded, backlogOnboarded]) => {
      localStorage.setItem(onboarded, 'true');
      localStorage.setItem(backlogOnboarded, 'true');
    },
    [ONBOARDED_KEY, BACKLOG_ONBOARDED_KEY],
  );
}

/** Boots one token-mode server; the caller stops it in afterAll. */
export async function startTokenModeServer(label: string, passkeyProxyHost?: string, featureFlags?: Record<string, boolean>): Promise<TestServer> {
  const server = new TestServer({
    port: 0,
    testDir: `/tmp/stapler-squad-test-${label}-${process.pid}`,
    seedSessions: 0,
    liveSeedSessions: 0,
    requireLocalAuth: true,
    passkeyProxyHost,
    featureFlags,
  });
  await server.start();
  return server;
}

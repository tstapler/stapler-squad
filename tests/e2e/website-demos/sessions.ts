// @feature website-demos
// Helpers for scenes that start sessions: open the omnibar, wait for the canned agent to
// answer, show that session, and remove it so retries and later captures start clean.
import { expect, type Locator, type Page } from '@playwright/test';
import { terminalConnected } from './dashboard';

const ANSWER_TIMEOUT_MS = 90_000;

async function rpc<T>(baseURL: string, method: string, data: unknown): Promise<T> {
  const res = await fetch(`${baseURL}/api/session.v1.SessionService/${method}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) });
  if (!res.ok) throw new Error(`${method}: HTTP ${res.status} ${await res.text()}`);
  return (await res.json()) as T;
}

export async function deleteSessions(baseURL: string, title: RegExp): Promise<void> {
  const { sessions = [] } = await rpc<{ sessions?: { id: string; title: string }[] }>(baseURL, 'ListSessions', { includeHidden: true });
  for (const s of sessions.filter((x) => title.test(x.title))) await rpc(baseURL, 'DeleteSession', { id: s.id, force: true });
}

export const OMNIBAR_INPUT = 'role=combobox[name="Session source input"]';

/** The page must already show its landmark, or the shortcut can arrive before the app listens. */
export async function openOmnibar(page: Page): Promise<Locator> {
  await page.keyboard.press('Control+k');
  const input = page.locator(OMNIBAR_INPUT);
  await expect(input).toBeVisible();
  await input.fill('');
  return input;
}

/** Escape steps back one level at a time (suggestions, form, omnibar). */
export async function closeOmnibar(page: Page): Promise<void> {
  const input = page.locator(OMNIBAR_INPUT);
  for (let i = 0; i < 4 && (await input.isVisible()); i++) await page.keyboard.press('Escape');
  await expect(input).toBeHidden();
}

/** The id of the session the app navigated to after creating one. */
export async function createdSessionId(page: Page): Promise<string> {
  await page.waitForURL(/[?&]session=/);
  return new URL(page.url()).searchParams.get('session')!;
}

/** The terminal draws on a canvas, so what it holds is read from the server. */
export async function agentAnswered(page: Page, sessionId: string, expected: RegExp): Promise<void> {
  const base = new URL(page.url()).origin;
  const content = async () => (await rpc<{ content?: string }>(base, 'GetTerminalSnapshot', { sessionId, lastNLines: 60 })).content ?? '';
  await expect.poll(content, { message: `session ${sessionId} never showed ${expected}`, timeout: ANSWER_TIMEOUT_MS }).toMatch(expected);
}

/** Loads the session afresh (a view opened during creation can stay on its first frame) and gives it the window. */
export async function showSessionTerminal(page: Page, sessionId: string): Promise<void> {
  await page.goto(`/?session=${sessionId}`);
  await page.getByRole('tab', { name: /terminal/i }).first().click();
  await page.getByRole('button', { name: 'Close pane' }).first().click();
  await terminalConnected(page);
}

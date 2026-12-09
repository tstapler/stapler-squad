// @feature window:switch
/**
 * Workspace bar: resizing never rewrites the saved arrangement, "Auto layout to fit current
 * screen" re-flows without losing sessions, and the sessions switcher focuses its pick.
 */
import { test, expect, type Page } from '@playwright/test';
import { SessionClient } from './helpers/session-client';
import { baseUrl } from './helpers/base-url';
import { WindowTabStripPage } from './pages/WindowTabStripPage';

type Node =
  | { type: 'leaf'; id: string; viewKind: string; sessionId: string | null; activeTab: 'terminal' }
  | { type: 'split'; id: string; direction: 'vertical' | 'horizontal'; ratio: number; first: Node; second: Node };

const client = new SessionClient(baseUrl());
let sessionIds: string[] = [];
const titles = [`layout-a-${Date.now()}`, `layout-b-${Date.now()}`];

test.beforeAll(async () => {
  sessionIds = [];
  for (const title of titles) {
    sessionIds.push((await client.createSession({ title, path: '/tmp', program: 'bash' })).id);
  }
});

test.afterAll(async () => {
  for (const id of sessionIds) await client.deleteSession(id, true);
});

const leaf = (id: string, viewKind: string, sessionId: string | null = null): Node => ({
  type: 'leaf', id, viewKind, sessionId, activeTab: 'terminal',
});
const split = (id: string, direction: 'vertical' | 'horizontal', ratio: number, first: Node, second: Node): Node => ({
  type: 'split', id, direction, ratio, first, second,
});

/** Opens `/` with a saved layout of the session list plus both sessions, split along `direction`. */
async function openWithLayout(page: Page, direction: 'vertical' | 'horizontal'): Promise<Node> {
  const root = split(
    's1', direction, 0.3,
    leaf('pane-list', 'session-list'),
    split('s2', direction, 0.5, leaf('pane-a', 'session-detail', sessionIds[0]), leaf('pane-b', 'session-detail', sessionIds[1])),
  );
  await page.addInitScript((paneRoot) => {
    localStorage.setItem('stapler-squad:onboarded', 'true');
    if (localStorage.getItem('cockpit.windowLayout')) return;
    const paneState = { root: paneRoot, focusedPaneId: 'pane-a', zoomedPaneId: null };
    localStorage.setItem(
      'cockpit.windowLayout',
      JSON.stringify({ version: 2, revision: 0, windows: [{ id: 'win-e2e', name: 'Window 1', paneState }] }),
    );
  }, root);
  await page.goto('/');
  await new WindowTabStripPage(page).waitForLoaded();
  return root;
}

const persisted = (page: Page) =>
  page.evaluate(() => JSON.parse(localStorage.getItem('cockpit.windowLayout') ?? '{}').windows[0].paneState);

/** "(a|b)" is side by side, "[a/b]" is stacked; leaves print their assigned session. */
const shape = (n: Node): string => {
  if (n.type === 'leaf') return n.sessionId ?? n.viewKind;
  const [open, sep, close] = n.direction === 'vertical' ? ['(', '|', ')'] : ['[', '/', ']'];
  return `${open}${shape(n.first)}${sep}${shape(n.second)}${close}`;
};

const autoLayoutButton = (page: Page) => page.getByTestId('workspace-auto-layout-button');

test('saved arrangement is unchanged after resizing narrow and back in steps', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  const root = await openWithLayout(page, 'vertical');
  await expect(autoLayoutButton(page)).toBeVisible();

  for (const width of [1200, 950, 880, 700, 390, 700, 880, 950, 1200, 1500]) {
    await page.setViewportSize({ width, height: 900 });
    // The button tracks the 900px breakpoint, so this waits for the app to have seen each step.
    await expect(autoLayoutButton(page)).toHaveCount(width < 900 ? 0 : 1);
  }
  // A focus change forces a save after the round trip, so the stored tree is current.
  await page.getByTestId('pane-leaf-pane-b').click();
  await expect.poll(async () => (await persisted(page)).focusedPaneId).toBe('pane-b');
  expect((await persisted(page)).root).toEqual(root);
});

test('auto layout turns a stacked layout into list plus columns and keeps every session', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await openWithLayout(page, 'horizontal');

  await autoLayoutButton(page).click();

  const [a, b] = sessionIds;
  await expect.poll(async () => shape((await persisted(page)).root)).toBe(`(session-list|(${a}|${b}))`);
});

test('workspace sessions switcher focuses the picked terminal', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await openWithLayout(page, 'vertical');
  const target = page.getByTestId('pane-leaf-pane-b');
  await expect(target.getByRole('textbox', { name: 'Terminal input' })).toBeAttached({ timeout: 20_000 });

  await page.getByTestId('workspace-sessions-button').click();
  const dialog = page.getByRole('dialog', { name: 'Workspace sessions' });
  await dialog.getByRole('searchbox', { name: 'Search sessions in this workspace' }).fill(titles[1]);
  await page.keyboard.press('Enter');

  await expect(dialog).toBeHidden();
  await expect(target.getByRole('textbox', { name: 'Terminal input' })).toBeFocused();
});

test('workspace sessions switcher filters to an empty state and closes', async ({ page }) => {
  await openWithLayout(page, 'vertical');

  await page.getByTestId('workspace-sessions-button').click();
  const dialog = page.getByRole('dialog', { name: 'Workspace sessions' });
  await expect(dialog).toBeVisible();

  await dialog.getByRole('searchbox', { name: 'Search sessions in this workspace' }).fill('no-such-session-xyz');
  await expect(dialog.getByText(/No sessions match/)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});

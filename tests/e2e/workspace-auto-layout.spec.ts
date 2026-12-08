// @feature window:switch
/**
 * Workspace bar: "Auto layout to fit current screen" really re-arranges the panes
 * (stack when narrow, list + columns when wide) while keeping every pane and its
 * session, and the "Sessions in this workspace" switcher reaches every session.
 */
import { test, expect, type Page } from '@playwright/test';
import { SessionClient } from './helpers/session-client';
import { baseUrl } from './helpers/base-url';
import { WindowTabStripPage } from './pages/WindowTabStripPage';

const LAYOUT_KEY = 'cockpit.windowLayout';

interface PersistedNode { type: string; direction?: string; sessionId?: string | null; viewKind?: string; id: string; first?: PersistedNode; second?: PersistedNode }
interface Persisted { windows: { id: string; paneState: { root: PersistedNode; focusedPaneId: string } }[] }

const readLayout = (page: Page): Promise<Persisted> =>
  page.evaluate((key) => JSON.parse(localStorage.getItem(key) ?? '{"windows":[]}'), LAYOUT_KEY);

const leavesOf = (n: PersistedNode): PersistedNode[] =>
  n.type === 'leaf' ? [n] : [...leavesOf(n.first as PersistedNode), ...leavesOf(n.second as PersistedNode)];
const directionsOf = (n: PersistedNode): string[] =>
  n.type === 'leaf' ? [] : [n.direction as string, ...directionsOf(n.first as PersistedNode), ...directionsOf(n.second as PersistedNode)];

const sessionIds = (root: PersistedNode) =>
  leavesOf(root).map((l) => l.sessionId).filter(Boolean).sort();

let titles: string[] = [];
let ids: string[] = [];

test.beforeEach(async ({ context }) => {
  const client = new SessionClient(baseUrl());
  const stamp = Date.now();
  titles = [1, 2, 3].map((i) => `e2e-ws-${stamp}-${i}`);
  const created = await Promise.all(titles.map((title) => client.createSession({ title, path: '/tmp', program: 'bash' })));
  ids = created.map((s) => s.id);

  // One workspace: session list on the left, three detail panes in a single row (a wide-monitor layout).
  const leaf = (id: string, sessionId: string | null, viewKind: string) => ({ type: 'leaf', id, viewKind, sessionId, activeTab: 'terminal' });
  const v = (id: string, first: unknown, second: unknown) => ({ type: 'split', id, direction: 'vertical', ratio: 0.5, first, second });
  const root = v('s0', leaf('L', null, 'session-list'),
    v('s1', leaf('a', ids[0], 'session-detail'), v('s2', leaf('b', ids[1], 'session-detail'), leaf('c', ids[2], 'session-detail'))));
  const layout = { version: 2, revision: 1, windows: [{ id: 'ws1', name: 'Window 1', paneState: { root, focusedPaneId: 'a', zoomedPaneId: null } }] };
  await context.addInitScript(([key, value]) => {
    if (!localStorage.getItem(key)) localStorage.setItem(key, value);
    localStorage.setItem('stapler-squad:onboarded', 'true');
  }, [LAYOUT_KEY, JSON.stringify(layout)] as const);
});

test('auto layout re-arranges panes for the viewport and keeps every session', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await page.goto('/');
  await new WindowTabStripPage(page).waitForLoaded();

  const before = (await readLayout(page)).windows[0].paneState.root;
  expect(directionsOf(before).every((d) => d === 'vertical')).toBe(true);
  expect(sessionIds(before)).toEqual([...ids].sort());

  // Wide: list column + a two-column detail grid, so a horizontal split now exists.
  await page.getByTestId('workspace-auto-layout-button').click();
  await expect.poll(async () => directionsOf((await readLayout(page)).windows[0].paneState.root).includes('horizontal')).toBe(true);
  const wide = (await readLayout(page)).windows[0].paneState.root;
  expect(sessionIds(wide)).toEqual([...ids].sort());
  expect(leavesOf(wide)).toHaveLength(4);

  // Narrow: a plain stack of every pane.
  await page.setViewportSize({ width: 700, height: 900 });
  await page.getByTestId('workspace-auto-layout-button').click();
  await expect.poll(async () => new Set(directionsOf((await readLayout(page)).windows[0].paneState.root)).size).toBe(1);
  const narrow = (await readLayout(page)).windows[0].paneState.root;
  expect(directionsOf(narrow).every((d) => d === 'horizontal')).toBe(true);
  expect(sessionIds(narrow)).toEqual([...ids].sort());
  expect(leavesOf(narrow)).toHaveLength(4);
});

test('workspace sessions switcher reaches every session, even ones not on screen', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 900 });
  await page.goto('/');
  await new WindowTabStripPage(page).waitForLoaded();

  await page.getByTestId('workspace-sessions-button').click();
  const dialog = page.getByRole('dialog', { name: 'Workspace sessions' });
  await expect(dialog.getByTestId('workspace-session-option')).toHaveCount(3);

  const search = dialog.getByRole('searchbox');
  await search.fill(titles[2]);
  await expect(dialog.getByTestId('workspace-session-option')).toHaveCount(1);
  await search.press('Enter');

  await expect(dialog).toBeHidden();
  await expect.poll(async () => (await readLayout(page)).windows[0].paneState.focusedPaneId).toBe('c');

  await page.getByTestId('workspace-sessions-button').click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Workspace sessions' })).toBeHidden();
});

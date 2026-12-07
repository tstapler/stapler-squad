// @feature window:switch
/**
 * Workspace bar: "Auto layout to fit current screen" keeps every pane, and the
 * "Sessions in this workspace" switcher opens, filters and closes.
 */
import { test, expect, type Page } from '@playwright/test';
import { WindowTabStripPage } from './pages/WindowTabStripPage';

test.beforeEach(async ({ context }) => {
  await context.addInitScript(() => localStorage.setItem('stapler-squad:onboarded', 'true'));
});

const persistedLeafCount = (page: Page) =>
  page.evaluate(() => {
    const count = (n: { type?: string; first?: unknown; second?: unknown } | undefined): number =>
      !n ? 0 : n.type === 'leaf' ? 1 : count(n.first as never) + count(n.second as never);
    const raw = localStorage.getItem('cockpit.windowLayout');
    const parsed = raw ? JSON.parse(raw) : { windows: [] };
    return parsed.windows.reduce((sum: number, w: { paneState: { root: never } }) => sum + count(w.paneState.root), 0);
  });

test('auto layout keeps all panes when the viewport shrinks', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await page.goto('/');
  await new WindowTabStripPage(page).waitForLoaded();
  await expect.poll(() => persistedLeafCount(page)).toBeGreaterThan(1);
  const before = await persistedLeafCount(page);

  await page.setViewportSize({ width: 700, height: 900 });
  await page.getByTestId('workspace-auto-layout-button').click();

  // Layout writes are debounced 300ms; the leaf count must stay the same afterwards.
  await expect.poll(() => persistedLeafCount(page)).toBe(before);
});

test('workspace sessions switcher opens, filters and closes', async ({ page }) => {
  await page.goto('/');
  await new WindowTabStripPage(page).waitForLoaded();

  await page.getByTestId('workspace-sessions-button').click();
  const dialog = page.getByRole('dialog', { name: 'Workspace sessions' });
  await expect(dialog).toBeVisible();

  await dialog.getByRole('searchbox', { name: 'Search sessions in this workspace' }).fill('no-such-session-xyz');
  await expect(dialog.getByText(/No sessions (match|in this workspace)/)).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});

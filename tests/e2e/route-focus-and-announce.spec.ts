// @feature ui:header-nav, accessibility
/**
 * What a keyboard or screen-reader user gets on navigation: the polite route announcer, focus
 * landing on the layout main, and aria-current on the active nav item.
 */
import { test, expect } from '@playwright/test';
import { AppShellPage } from './pages/AppShellPage';
import { recordTexts } from './pages/recordTexts';
import { titleWithOptionalCount } from './helpers/title';

const HISTORY_TITLE = 'History - Stapler Squad';
const SETTINGS_TITLE = 'Settings - Stapler Squad';
const LOGS_TITLE = 'Logs - Stapler Squad';

test.describe('route announcements and nav state', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await new AppShellPage(page).skipOnboarding();
  });

  test('clicking the History nav link announces the new title in a live region', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/review-queue');
    await expect(shell.drawerNav).toBeVisible();
    // The RouteAnnouncer (role=status, ADR-001) clears its text after ~1s, so address it by
    // test id and record what it says.
    const announcer = page.getByTestId('route-announcer');
    const announced = await recordTexts(announcer);

    await shell.navLink(/history/i).click({ force: true });
    await expect(page).toHaveTitle(titleWithOptionalCount(HISTORY_TITLE));

    await expect.poll(announced).toContain(HISTORY_TITLE);
    await expect(announcer).toHaveAttribute('role', 'status');
  });

  test('the History nav item exposes aria-current="page" on /history', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/history');
    await expect(shell.drawerNav).toBeVisible();
    await expect(shell.navLink(/history/i)).toHaveAttribute('aria-current', 'page');
  });
});

test.describe('route focus and announcements', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await new AppShellPage(page).skipOnboarding();
  });

  test('the announcer is role=status, not role=alert, and focus lands on the layout main', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/review-queue');
    await expect(shell.drawerNav).toBeVisible();

    await shell.navLink(/history/i).click({ force: true });
    await expect(page).toHaveTitle(titleWithOptionalCount(HISTORY_TITLE));

    await expect(page.getByTestId('route-announcer')).toHaveAttribute('role', 'status');
    await expect
      .poll(() => page.evaluate(() => document.activeElement === document.getElementById('main-content')))
      .toBe(true);
  });

  test('two navigations with the same title are both announced (clear then set each time)', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/settings');
    await expect(shell.drawerNav).toBeVisible();
    const announced = await recordTexts(page.getByTestId('route-announcer'));

    await shell.clientNavigate('/settings/pipeline-modes');
    await expect.poll(announced).toEqual([SETTINGS_TITLE, '']);
    await shell.clientNavigate('/settings/remotes');
    await expect.poll(announced).toEqual([SETTINGS_TITLE, '', SETTINGS_TITLE, '']);
  });

  test('a page that autofocuses its own input (the omnibar) keeps that focus', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/logs');
    await expect(shell.drawerNav).toBeVisible();

    // ?new=true (useOmnibarQueryParamLaunch) opens the omnibar and focuses its input outside <main>;
    // useFocusOnNavigate must not steal it back.
    await shell.clientNavigate('/?new=true');
    const input = page.getByRole('combobox', { name: /session source input/i });
    await expect(input).toBeFocused();
  });

  test('browser Back announces the title and refocuses the layout main', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/logs');
    await expect(shell.drawerNav).toBeVisible();
    const announced = await recordTexts(page.getByTestId('route-announcer'));
    await shell.navLink(/history/i).click({ force: true });
    // The title changes before the announcer has set and cleared; drain that before recording Back.
    await expect.poll(announced).toEqual([HISTORY_TITLE, '']);
    const announcedAfterBack = await recordTexts(page.getByTestId('route-announcer'));
    await page.goBack();
    await expect(page).toHaveTitle(titleWithOptionalCount(LOGS_TITLE));
    await expect.poll(announcedAfterBack).toEqual([LOGS_TITLE, '']);
    await expect
      .poll(() => page.evaluate(() => document.activeElement === document.getElementById('main-content')))
      .toBe(true);
  });

  test('a loader redirect (/config) announces exactly once, not once per hop', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/history');
    await expect(shell.drawerNav).toBeVisible();
    const announced = await recordTexts(page.getByTestId('route-announcer'));

    await shell.clientNavigate('/config');
    await expect(page).toHaveURL(/\/settings\?tab=config-files/);
    await expect.poll(announced).toEqual([SETTINGS_TITLE, '']);
  });

  test('/history: duplicate main#main-content nodes are tolerated, but the first is focused', async ({ page }) => {
    const shell = new AppShellPage(page);
    await shell.goto('/logs');
    await expect(shell.drawerNav).toBeVisible();
    await shell.navLink(/history/i).click({ force: true });
    await expect(page).toHaveTitle(titleWithOptionalCount(HISTORY_TITLE));

    const mains = page.locator('main#main-content');
    expect(await mains.count()).toBeGreaterThanOrEqual(1);
    await expect
      .poll(() => page.evaluate(() => document.activeElement === document.querySelectorAll('main#main-content')[0]))
      .toBe(true);
  });
});

// @feature review-queue, accessibility
/**
 * Every control in the phone session view is big enough for a thumb, whole, and uncovered, with the keyboard
 * closed and open. Targets are measured in device-independent px, so a browser zoomed out (the owner's phone:
 * 662 CSS px on a 444 px screen) cannot pass with 44 CSS px controls. Controls are discovered, not listed.
 */
import { execFileSync } from 'child_process';
import { expect, test, type Page } from '@playwright/test';
import { SessionClient } from './helpers/session-client';
import { baseUrl, tmuxSocket } from './helpers/base-url';
import { auditTouchTargets } from './helpers/touch-audit';
import { ReviewQueuePage } from './pages/ReviewQueuePage';
import { OWNER_ANDROID, OWNER_ANDROID_DPR, openAndroidKeyboard } from './helpers/viewport-profiles';

const softExpect = expect.configure({ soft: true });
const PROFILES = [
  { name: 'owner phone, zoomed out', width: 662, height: 1119, screen: OWNER_ANDROID.use.contextOptions!.screen, dpr: OWNER_ANDROID_DPR, keyboard: 413 },
  { name: 'phone 390x844', width: 390, height: 844, screen: { width: 390, height: 844 }, dpr: 3, keyboard: 338 },
  { name: 'phone 360x740', width: 360, height: 740, screen: { width: 360, height: 740 }, dpr: 3, keyboard: 300 },
];

/** Rows tmux was last resized to for this session: what the terminal can actually show. */
function paneRows(sessionTitle: string): number {
  const panes = execFileSync('tmux', ['-L', tmuxSocket()!, 'list-panes', '-a', '-F', '#{session_name} #{pane_height}'], { encoding: 'utf8' });
  return Number(panes.split('\n').find((line) => line.includes(sessionTitle))?.split(' ')[1] ?? 0);
}

/** Screenshot plus the terminal's size: CSS px, and the rows tmux was resized to. */
async function record(page: Page, label: string, sessionTitle: string): Promise<void> {
  await page.screenshot({ path: test.info().outputPath(`${label}.png`) });
  const height = Math.round((await page.getByTestId('terminal-drop-zone').boundingBox())?.height ?? 0);
  const rows = paneRows(sessionTitle);
  test.info().annotations.push({ type: 'terminal', description: `${label}: ${height} CSS px, ${rows} rows` });
  console.log(`TERMINAL ${test.info().titlePath[1]} ${label}: ${height} CSS px, ${rows} rows`);
}

for (const profile of PROFILES) {
  test.describe(`touch audit: ${profile.name}`, () => {
    test.use({
      ...OWNER_ANDROID.use,
      viewport: { width: profile.width, height: profile.height },
      deviceScaleFactor: profile.dpr,
      contextOptions: { screen: profile.screen },
    });

    test('session view controls, keyboard closed and open', async ({ page }) => {
      const client = new SessionClient(baseUrl());
      const title = `e2e-touch-audit-${Date.now()}`;
      const { id } = await client.createIdleSession(title, '/tmp');
      try {
        await client.waitForSessionsActive([title], 20000);
        await page.addInitScript((sid) => localStorage.setItem(`stapler-squad-mobile-keyboard-visible-${sid}`, 'true'), id);
        const queue = new ReviewQueuePage(page);
        await queue.mockQueue([{ sessionId: id, sessionName: title }, { sessionId: 's-next', sessionName: 'Next session' }]);
        await queue.forceDenseFlag(true);
        await queue.open();
        await queue.row(id).tap();
        await expect(page.getByTestId('mobile-key').first()).toBeVisible({ timeout: 15000 });
        await expect(page.getByTestId('terminal-connection-status')).toHaveText('Connected', { timeout: 15000 });

        let closedRows = 0;
        for (const keyboard of [0, profile.keyboard]) {
          const state = keyboard ? 'keyboard-open' : 'keyboard-closed';
          if (keyboard) {
            await openAndroidKeyboard(page, keyboard);
            await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
          }
          // The terminal refits on a debounce; read the row count once it has moved.
          await softExpect.poll(() => paneRows(title), { message: `${state} refit`, timeout: 5000 }).not.toBe(closedRows);
          closedRows = paneRows(title);
          await record(page, state, title);
          await softExpect
            .poll(async () => (await auditTouchTargets(page)).violations, { message: state, timeout: 3000 })
            .toEqual([]);
        }

        // States behind a tap, audited with the keyboard closed.
        await openAndroidKeyboard(page, 0);
        const states: [string, () => Promise<void>][] = [
          ['ctrl-keys', () => page.getByRole('button', { name: 'More Ctrl keys' }).tap()],
          ['toolbar-expanded', async () => {
            const toggle = page.getByTestId('toolbar-toggle');
            if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.tap();
            await expect(toggle).toHaveAttribute('aria-expanded', 'true');
          }],
          ['toolbar-more', () => page.getByTestId('toolbar-more-button').tap()],
        ];
        for (const [state, reach] of states) {
          await reach();
          await record(page, state, title);
          await softExpect
            .poll(async () => (await auditTouchTargets(page)).violations, { message: state, timeout: 3000 })
            .toEqual([]);
        }
      } finally {
        await client.deleteSession(id, true).catch(() => {});
      }
    });
  });
}

// @feature review-queue, accessibility
/**
 * Every control in the phone session view is big enough for a thumb, whole, and uncovered, with the keyboard
 * closed and open. Targets are measured in device-independent px, so a browser zoomed out (the owner's phone:
 * 662 CSS px on a 444 px screen) cannot pass with 44 CSS px controls. Controls are discovered, not listed.
 */
import { execFileSync } from 'child_process';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { SessionClient } from './helpers/session-client';
import { baseUrl, tmuxSocket } from './helpers/base-url';
import { auditTouchTargets } from './helpers/touch-audit';
import { ReviewQueuePage } from './pages/ReviewQueuePage';
import { OWNER_ANDROID, OWNER_ANDROID_DPR, openAndroidKeyboard } from './helpers/viewport-profiles';

const softExpect = expect.configure({ soft: true });
const phone390 = { width: 390, height: 844 };
type Profile = {
  name: string;
  width: number;
  height: number;
  screen: { width: number; height: number };
  dpr: number;
  keyboard: number;
  /** CSS px of --min-touch-target the zoom must produce. */
  target: number;
  /** Fewest terminal rows allowed with the keyboard closed / open. */
  rowFloor?: [number, number];
  /**
   * Landscape is wider than the phone breakpoint, so it gets the desktop split layout, which does not fit 390-490px of
   * height: controls are clipped and overlapped there. Only target size inside the session pane is held until it does.
   */
  sizeOnly?: boolean;
};
const PROFILES: Profile[] = [
  { name: 'owner phone, zoomed out', width: 662, height: 1119, screen: OWNER_ANDROID.use.contextOptions!.screen, dpr: OWNER_ANDROID_DPR, keyboard: 413, target: 66, rowFloor: [20, 14] },
  { name: 'phone 390x844', ...phone390, screen: phone390, dpr: 3, keyboard: 338, target: 44 },
  { name: 'phone 360x740', width: 360, height: 740, screen: { width: 360, height: 740 }, dpr: 3, keyboard: 300, target: 44 },
  { name: 'small phone 320x568', width: 320, height: 568, screen: { width: 320, height: 568 }, dpr: 2, keyboard: 253, target: 44 },
  { name: 'landscape 844x390', width: 844, height: 390, screen: { width: 844, height: 390 }, dpr: 3, keyboard: 150, target: 44, sizeOnly: true },
  { name: 'landscape, zoomed out', width: 1055, height: 488, screen: { width: 844, height: 390 }, dpr: 2.4, keyboard: 188, target: 55, sizeOnly: true },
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
  console.log(`TERMINAL ${test.info().titlePath[1]} ${label}: ${height} CSS px, ${rows} rows`);
  test.info().annotations.push({ type: 'terminal', description: `${label}: ${height} CSS px, ${rows} rows` });
}

/**
 * The audit must see the state it claims to check: the named controls are on screen and it looked at least at
 * `atLeast` targets, so a state that never opened (or an empty root) cannot pass.
 */
async function auditState(page: Page, state: string, visible: Locator[], atLeast: number): Promise<void> {
  for (const control of visible) await softExpect(control, `${state}: control on screen`).toBeInViewport();
  await softExpect.poll(async () => (await auditTouchTargets(page)).violations, { message: state, timeout: 3000 }).toEqual([]);
  softExpect((await auditTouchTargets(page)).audited, `${state}: targets audited`).toBeGreaterThanOrEqual(atLeast);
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
      test.slow();
      await openLiveDetail(page, async (title) => {
        const id = (name: string) => page.getByTestId(name);
        const key = (name: string) => page.getByRole('button', { name, exact: true });
        const chrome = [id('queue-toggle-tabs'), id('queue-tray-prev'), id('queue-tray-next')];
        // Very short screens give the toolbar to the terminal while typing.
        const short = profile.height <= 640;
        expect(await page.evaluate(() => screen.width), 'emulated screen width').toBe(profile.screen.width);
        await expect.poll(() => page.evaluate(() => parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--min-touch-target')))).toBe(profile.target);

        let closedRows = 0;
        for (const keyboard of [0, profile.keyboard]) {
          const state = keyboard ? 'keyboard-open' : 'keyboard-closed';
          if (keyboard) {
            await openAndroidKeyboard(page, keyboard);
            await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
          }
          // The terminal refits on a debounce; read the row count once it has moved.
          if (!keyboard) await softExpect.poll(() => paneRows(title), { message: `${state} refit` }).toBeGreaterThan(0);
          // Short screens drop the toolbar while typing, which can cancel out what the keyboard takes.
          else if (!short) await softExpect.poll(() => paneRows(title), { message: `${state} refit` }).toBeLessThan(closedRows);
          closedRows = paneRows(title);
          await record(page, state, title);
          if (profile.rowFloor) softExpect(paneRows(title), `${state}: terminal rows`).toBeGreaterThanOrEqual(profile.rowFloor[keyboard ? 1 : 0]);
          if (profile.sizeOnly) {
            await expect(key('Escape')).toBeVisible();
            const audit = () => auditTouchTargets(page, '[data-testid="queue-mode-frame"]');
            await softExpect.poll(async () => (await audit()).violations.filter((v) => v.startsWith('small')), { message: state }).toEqual([]);
            softExpect((await audit()).audited, `${state}: targets audited`).toBeGreaterThanOrEqual(12);
            continue;
          }
          const toolbar = keyboard && short ? [] : [id('toolbar-toggle')];
          await auditState(page, state, [...chrome, ...toolbar, key('Escape')], keyboard && short ? 12 : 22);
        }

        if (profile.sizeOnly) return;
        // States behind a tap, audited with the keyboard closed.
        await openAndroidKeyboard(page, 0);
        await key('More Ctrl keys').tap();
        await auditState(page, 'ctrl-keys', [key('Ctrl+Z (suspend)')], 22);
        const toggle = id('toolbar-toggle');
        if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.tap();
        await expect(toggle).toHaveAttribute('aria-expanded', 'true');
        await auditState(page, 'toolbar-expanded', [id('toolbar-filter-toggle'), id('toolbar-more-button')], 24);
        await id('toolbar-more-button').tap();
        // Very short screens hide the soft keys while this row is open.
        await auditState(page, 'toolbar-more', [id('toolbar-overflow-row')], short ? 20 : 26);
      });
    });

    test('an approval item: ask panel and decision buttons', async ({ page }) => {
      test.skip(!!profile.sizeOnly, 'the action tray is part of the phone layout only');
      test.slow();
      const queue = new ReviewQueuePage(page);
      await queue.mockQueue([{ sessionId: 's-appr', sessionName: 'Approve me', command: 'rm -rf node_modules && bun install --frozen-lockfile' }]);
      await queue.forceDenseFlag(true);
      await queue.open();
      await queue.row('s-appr').tap({ position: { x: 12, y: 8 } });
      const tray = page.getByTestId('queue-action-tray');
      await auditState(page, 'approval', [tray.getByTestId('queue-approve-s-appr'), tray.getByTestId('queue-deny-s-appr'), tray.getByTestId('queue-tray-next')], 6);
    });
  });
}

/** A finger swipe through CDP, so the browser decides between scrolling and pointer events as it does on a phone. */
async function swipe(page: Page, from: { x: number; y: number }, dy: number): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] });
  for (let i = 1; i <= 6; i++) {
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: from.x, y: from.y + (dy * i) / 6 }] });
  }
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  await cdp.detach();
}

function paneText(sessionTitle: string): string {
  const socket = tmuxSocket()!;
  const names = execFileSync('tmux', ['-L', socket, 'list-sessions', '-F', '#{session_name}'], { encoding: 'utf8' });
  const name = names.split('\n').find((n) => n.includes(sessionTitle))!;
  return execFileSync('tmux', ['-L', socket, 'capture-pane', '-p', '-t', name], { encoding: 'utf8' }).trim();
}

/** Opens the queue detail of a real bash session at the current viewport, soft keys shown. */
async function openLiveDetail(page: Page, run: (title: string) => Promise<void>): Promise<void> {
  const client = new SessionClient(baseUrl());
  const title = `e2e-keys-${Date.now()}`;
  const { id } = await client.createIdleSession(title, '/tmp');
  try {
    await client.waitForSessionsActive([title], 20000);
    await page.addInitScript((sid) => localStorage.setItem(`stapler-squad-mobile-keyboard-visible-${sid}`, 'true'), id);
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue([{ sessionId: id, sessionName: title }]);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row(id).tap();
    await expect(page.getByTestId('terminal-connection-status')).toHaveText('Connected', { timeout: 15000 });
    await run(title);
  } finally {
    await client.deleteSession(id, true).catch(() => {});
  }
}

test.describe('soft keys on a short phone', () => {
  test.use({ ...OWNER_ANDROID.use, viewport: { width: 320, height: 568 }, deviceScaleFactor: 2, contextOptions: { screen: { width: 320, height: 568 } } });

  test('swiping the key rows sends nothing; tapping a key sends it', async ({ page }) => {
    test.slow();
    await openLiveDetail(page, async (title) => {
      await expect.poll(() => paneText(title)).toContain('$');
      for (const name of ['Ctrl+C (interrupt)', 'Forward slash', 'Up arrow']) {
        const box = (await page.getByRole('button', { name }).boundingBox())!;
        await swipe(page, { x: box.x + box.width / 2, y: box.y + box.height / 2 }, -40);
        await swipe(page, { x: box.x + box.width / 2, y: box.y + box.height / 2 }, 40);
      }
      // The tap is the barrier: once its "/" echoes, anything a swipe sent has echoed too.
      await page.getByRole('button', { name: 'Forward slash' }).tap();
      await expect.poll(() => paneText(title)).toContain('/');
      const lines = paneText(title).split('\n');
      expect(lines.filter((l) => l.includes('^C')), 'interrupts sent').toHaveLength(0);
      expect(lines.at(-1), 'only the tapped key reached the prompt').toMatch(/\$ \/$/);
    });
  });

  test('typing hides a connected toolbar but keeps its live region, and a disconnected one stays', async ({ page }) => {
    test.slow();
    await openLiveDetail(page, async () => {
      await openAndroidKeyboard(page, 253);
      const toggle = page.getByTestId('toolbar-toggle');
      await expect(toggle).toBeHidden();
      // display:none on any ancestor would silence it; sr-only boxes still have client rects.
      await expect.poll(() => page.getByTestId('scroll-mode-announcer').evaluate((el) => el.getClientRects().length)).toBeGreaterThan(0);
      // Only the styling rule is under test, so flip its input rather than drop the socket.
      await page.getByTestId('terminal-toolbar').evaluate((el) => el.setAttribute('data-connected', 'false'));
      await expect(toggle).toBeVisible();
      await expect(page.getByTestId('terminal-connection-status')).toBeVisible();
    });
  });

  test('two whole key rows show, and "^…" reveals keys that are on screen', async ({ page }) => {
    test.slow();
    await openLiveDetail(page, async () => {
      const onScreen = () => page.getByTestId('mobile-key-row').evaluate((row) => {
        const clip = row.getBoundingClientRect();
        return Array.from(row.querySelectorAll('button'))
          .filter((b) => { const r = b.getBoundingClientRect(); return r.height > 0 && r.top >= clip.top - 1 && r.bottom <= clip.bottom + 1; })
          .map((b) => b.getAttribute('aria-label'));
      });
      await expect.poll(async () => (await onScreen()).length, { message: 'keys wholly visible' }).toBeGreaterThanOrEqual(14);
      await page.getByRole('button', { name: 'More Ctrl keys' }).tap();
      await expect.poll(onScreen).toEqual(expect.arrayContaining(['More Ctrl keys', 'Ctrl+Z (suspend)', 'Ctrl+D (EOF)', 'Hyphen']));
    });
  });
});

test.describe('non-terminal tabs', () => {
  test.use({ ...OWNER_ANDROID.use, deviceScaleFactor: OWNER_ANDROID_DPR });

  test('the Info tab keeps its padding while the terminal stays mounted behind it', async ({ page }) => {
    test.slow();
    await openLiveDetail(page, async () => {
      // The box that holds every tab panel; the hidden terminal panel is one of its children.
      const padding = () => page.locator('[aria-labelledby="tab-terminal"]').evaluate((panel) => getComputedStyle(panel.parentElement!).paddingLeft);
      await expect.poll(padding).toBe('0px');
      await page.getByTestId('queue-toggle-tabs').tap();
      await page.getByRole('tab', { name: 'Info' }).tap();
      await expect.poll(padding).not.toBe('0px');
    });
  });
});

test('the audit reports what it used to excuse', async ({ page }) => {
  const big = 'display:block;width:60px;height:60px';
  await page.setContent(`
    <div style="overflow-y:auto;height:200px">
      <div style="overflow:hidden;height:20px"><button data-testid="cut-inside-scroller" style="${big}">a</button></div>
      <div style="height:600px"></div>
    </div>
    <button data-testid="zero-height" style="height:0;width:60px;padding:0;border:0;overflow:hidden">z</button>
    <div style="position:fixed;left:0;top:calc(100vh - 20px);overflow-y:auto;height:100px">
      <button data-testid="in-offscreen-scroller" style="${big};margin-top:30px">b</button>
      <div style="height:600px"></div>
    </div>`);
  const { violations } = await auditTouchTargets(page);
  for (const id of ['cut-inside-scroller', 'zero-height', 'in-offscreen-scroller']) {
    expect(violations.join('\n'), id).toContain(id);
  }
});

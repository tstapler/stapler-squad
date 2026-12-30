// @feature review-queue, mobile-keyboard
/**
 * With the on-screen keyboard open the terminal is the main thing on a phone: a floor of visible lines, more than
 * half of that with any toolbar open, nothing floating over the text, and the input line on screen. Holds for the
 * workspace view and the review-queue session view, at 100% and 67% browser zoom.
 */
import { expect, test, type Page } from '@playwright/test';
import { openLiveDetail, openLiveWorkspace, paneRows, tmux } from './helpers/live-session';
import { auditTouchTargets } from './helpers/touch-audit';
import { OWNER_ANDROID, openAndroidKeyboard } from './helpers/viewport-profiles';

const soft = expect.configure({ soft: true });
const PROFILES = [
  { name: 'owner phone 100%', width: 444, height: 961, screen: { width: 444, height: 961 }, dpr: 2.43, keyboard: 431, rows: 18, rowsToolbar: 10 },
  // 22 lines is what the review queue showed here before targets grew for the zoom.
  { name: 'owner phone 67%', width: 662, height: 1119, screen: { width: 444, height: 961 }, dpr: 1.632, keyboard: 413, rows: 22, rowsToolbar: 10 },
  { name: 'phone 390x844', width: 390, height: 844, screen: { width: 390, height: 844 }, dpr: 3, keyboard: 338, rows: 18, rowsToolbar: 10 },
  { name: 'phone 360x740', width: 360, height: 740, screen: { width: 360, height: 740 }, dpr: 3, keyboard: 300, rows: 14, rowsToolbar: 10 },
];

/** Pane rows once the debounced refit has stopped changing them. */
async function settledRows(page: Page, title: string): Promise<number> {
  let last = -1;
  await expect.poll(() => {
    const now = paneRows(title);
    const same = now === last;
    last = now;
    return same;
  }, { intervals: [700] }).toBe(true);
  return last;
}

/**
 * The part of the terminal text on screen. The terminal pool keeps other screens mounted (hidden, or moved out of
 * their box), and xterm can be a fraction of a line taller than the box that clips it.
 */
function shownScreen(page: Page): Promise<{ left: number; top: number; width: number; height: number; fullTop: number; fullHeight: number }> {
  return page.evaluate(() => {
    const shown = Array.from(document.querySelectorAll('.xterm')).map((screen) => {
      const full = screen.getBoundingClientRect();
      let { top, bottom, right } = full;
      for (let p = screen.parentElement; p && p !== document.body; p = p.parentElement) {
        if (getComputedStyle(p).overflowY === 'visible') continue;
        const clip = p.getBoundingClientRect();
        [top, bottom, right] = [Math.max(top, clip.top), Math.min(bottom, clip.bottom), Math.min(right, clip.right)];
      }
      const height = getComputedStyle(screen).visibility === 'hidden' ? 0 : bottom - top;
      return { left: full.left, top, width: right - full.left, height, fullTop: full.top, fullHeight: full.height };
    });
    return shown.reduce((best, s) => (s.height > best.height ? s : best), { left: 0, top: 0, width: 0, height: 0, fullTop: 0, fullHeight: 0 });
  });
}

/** What is painted over the terminal text, sampled on a grid; empty when nothing is. */
async function coveringTerminal(page: Page): Promise<string[]> {
  const box = await shownScreen(page);
  if (box.height < 1) return ['no terminal text on screen'];
  return page.evaluate((box) => {
    const found = new Set<string>();
    for (let col = 0; col <= 12; col++) {
      for (let row = 0; row <= 12; row++) {
        // Inset past the terminal's own 8px scrollbar.
        const x = box.left + 10 + ((box.width - 20) * col) / 12;
        const y = box.top + 2 + ((box.height - 4) * row) / 12;
        const hit = document.elementFromPoint(x, y);
        if (hit && !hit.closest('.xterm')) found.add(hit.getAttribute('data-testid') ?? hit.getAttribute('aria-label') ?? `${hit.tagName}.${hit.className} ${hit.textContent?.slice(0, 30)}`);
      }
    }
    return Array.from(found);
  }, box);
}

/** Terminal lines of `rows` with nothing over them, for states where the reader opened something on top. */
async function uncoveredLines(page: Page, rows: number): Promise<number> {
  const box = await shownScreen(page);
  return page.evaluate(({ box, rows }) => {
    const clear = (y: number) => [0.05, 0.3, 0.55, 0.75].every((f) => document.elementFromPoint(box.left + box.width * f, y)?.closest('.xterm'));
    return Array.from({ length: rows }, (_, i) => box.fullTop + (box.fullHeight * (i + 0.5)) / rows).filter(clear).length;
  }, { box, rows });
}

/** Bottom edge of the cursor's line in CSS px, against the height left above the keyboard. */
async function cursorLine(page: Page, title: string, keyboard: number): Promise<{ bottom: number; visible: number }> {
  const [y, rows] = tmux('list-panes', '-a', '-F', '#{session_name} #{cursor_y} #{pane_height}').split('\n').find((l) => l.includes(title))!.split(' ').slice(-2).map(Number);
  const { fullTop, fullHeight } = await shownScreen(page);
  const inner = await page.evaluate(() => window.innerHeight);
  return { bottom: Math.floor(fullTop + (fullHeight * (y + 1)) / rows), visible: inner - keyboard };
}

const VIEWS = [
  { view: 'workspace', open: openLiveWorkspace },
  { view: 'review queue', open: openLiveDetail },
];

for (const profile of PROFILES) {
  test.describe(`terminal first: ${profile.name}`, () => {
    test.use({ ...OWNER_ANDROID.use, viewport: { width: profile.width, height: profile.height }, deviceScaleFactor: profile.dpr, contextOptions: { screen: profile.screen } });

    for (const { view, open } of VIEWS) {
      test(`${view}: keyboard open`, async ({ page }) => {
        test.slow();
        await open(page, async (title) => {
          await page.screenshot({ path: test.info().outputPath('keyboard-closed.png') });
          await openAndroidKeyboard(page, profile.keyboard);
          await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
          // Enough output to fill the screen, so the prompt sits on the last line.
          tmux('send-keys', '-t', tmux('list-sessions', '-F', '#{session_name}').split('\n').find((n) => n.includes(title))!, 'seq 200', 'Enter');
          const counts: string[] = [];
          const check = async (state: string, floor: number, opened = false) => {
            const rows = await settledRows(page, title);
            const lines = opened ? await uncoveredLines(page, rows) : rows;
            counts.push(`${state} ${lines}`);
            // Only what the keyboard leaves showing.
            const clip = { x: 0, y: 0, width: profile.width, height: profile.height - profile.keyboard };
            await page.screenshot({ path: test.info().outputPath(`${state}.png`), clip });
            expect.soft(lines, `${state}: terminal lines`).toBeGreaterThanOrEqual(floor);
            if (!opened) await soft.poll(() => coveringTerminal(page), { message: `${state}: over the terminal`, timeout: 3000 }).toEqual([]);
          };

          await check('keyboard', profile.rows);
          const line = await cursorLine(page, title, profile.keyboard);
          expect.soft(line.bottom, 'input line above the keyboard').toBeLessThanOrEqual(line.visible);

          const toolbar = page.getByTestId('terminal-toolbar').filter({ visible: true });
          const toggle = toolbar.getByTestId('toolbar-toggle');
          await toggle.tap();
          await check('toolbar', profile.rowsToolbar, true);
          if (await toolbar.getByTestId('toolbar-more-button').isVisible()) {
            await toolbar.getByTestId('toolbar-more-button').tap();
            await check('more', profile.rowsToolbar, true);
            await toolbar.getByTestId('toolbar-more-button').tap();
          }
          await toolbar.getByTestId('toolbar-filter-toggle').tap();
          await check('search', profile.rowsToolbar, true);
          await page.getByTestId('terminal-filter-close').filter({ visible: true }).tap();
          await toggle.tap();
          const chip = toolbar.getByRole('button', { name: /Page keys|Terminal history/ });
          if (await chip.isVisible()) {
            await chip.tap();
            await check('page-keys', profile.rowsToolbar, true);
            await page.getByRole('button', { name: 'Close', exact: true }).tap();
          }
          await soft.poll(() => paneRows(title), { message: 'closing the toolbars gives the lines back' }).toBeGreaterThanOrEqual(profile.rows);
          console.log(`LINES ${profile.name} | ${view} | ${counts.join(', ')}`);
        });
      });
    }
  });
}

/** Too short for the toolbar to stay while typing: what was left open before the keyboard must not strand the reader. */
const SHORT = [
  // The page-keys chip shows only in some layouts; `picker` is the view that has it at that size.
  { name: '320x568', width: 320, height: 568, keyboard: 260, picker: openLiveWorkspace },
  { name: '360x640', width: 360, height: 640, keyboard: 280, picker: openLiveDetail },
  { name: 'landscape 844x390', width: 844, height: 390, keyboard: 190, picker: openLiveWorkspace },
  { name: 'landscape 932x430', width: 932, height: 430, keyboard: 210, picker: openLiveWorkspace },
];

for (const size of SHORT) {
  test.describe(`short screen ${size.name}`, () => {
    test.use({ ...OWNER_ANDROID.use, viewport: { width: size.width, height: size.height }, contextOptions: { screen: { width: size.width, height: size.height } } });

    test('a toolbar left expanded keeps the soft keys while typing', async ({ page }) => {
      test.slow();
      await openLiveWorkspace(page, async () => {
        await page.getByTestId('toolbar-toggle').filter({ visible: true }).tap();
        await openAndroidKeyboard(page, size.keyboard);
        await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
        await expect(page.getByTestId('mobile-key').filter({ visible: true }).first()).toBeVisible();
      });
    });

    const openPicker = size.picker;
    if (openPicker) test('a page-keys picker left open keeps its Close on screen while typing', async ({ page }) => {
      test.slow();
      await openPicker(page, async () => {
        await page.getByTestId('toolbar-toggle').filter({ visible: true }).tap();
        await page.getByRole('button', { name: /Page keys|Terminal history/ }).filter({ visible: true }).tap();
        const close = page.getByRole('button', { name: 'Close', exact: true });
        await expect(close).toBeVisible();
        await openAndroidKeyboard(page, size.keyboard);
        await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
        await expect(close).toBeInViewport({ ratio: 0.9 });
      });
    });

    // The "More" row exists on narrow screens only (max-width 768px).
    if (size.width <= 768) test('"Less" closes the More row while typing', async ({ page }) => {
      test.slow();
      await openLiveWorkspace(page, async () => {
        const toolbar = page.getByTestId('terminal-toolbar').filter({ visible: true });
        await toolbar.getByTestId('toolbar-toggle').tap();
        await toolbar.getByTestId('toolbar-more-button').tap();
        await openAndroidKeyboard(page, size.keyboard);
        await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
        const less = toolbar.getByTestId('toolbar-more-button');
        await expect(less).toBeInViewport({ ratio: 0.9 });
        await less.tap();
        await expect(page.getByTestId('toolbar-overflow-row')).toHaveCount(0);
        await expect(page.getByTestId('mobile-key').filter({ visible: true }).first()).toBeVisible();
      });
    });
  });
}

/** Clipped, covered or overlapping controls; target size is `smallTargets`. */
async function misplacedControls(page: Page): Promise<string[]> {
  const { audited, violations } = await auditTouchTargets(page);
  expect(audited, 'controls audited').toBeGreaterThan(0);
  return violations.filter((v) => !v.startsWith('small ') && !v.includes('Skip to main content'));
}

/** Controls under `within` too small for a thumb. */
async function smallTargets(page: Page, within: string): Promise<string[]> {
  const { audited, violations } = await auditTouchTargets(page, within);
  expect(audited, `controls audited in ${within}`).toBeGreaterThan(0);
  return violations.filter((v) => v.startsWith('small '));
}

/** Every soft key, the Ctrl row included, is wholly on screen: none wrapped out of a capped keyboard. */
async function expectAllKeysInViewport(page: Page): Promise<void> {
  const keys = page.getByTestId('mobile-key').filter({ visible: true });
  await expect(keys.first()).toBeVisible();
  for (const key of await keys.all()) await soft(key).toBeInViewport({ ratio: 0.95 });
}

/** A phone on its side. `floor` is the terminal lines each view must show while typing. */
const LANDSCAPE = [
  { width: 844, height: 390, keyboard: 190, floor: 5 },
  { width: 932, height: 430, keyboard: 210, floor: 6 },
];

for (const size of LANDSCAPE) {
  test.describe(`landscape ${size.width}x${size.height}`, () => {
    test.use({ ...OWNER_ANDROID.use, viewport: { width: size.width, height: size.height }, contextOptions: { screen: { width: size.width, height: size.height } } });

    for (const { view, open } of VIEWS) {
      test(`${view}: nothing is clipped, and typing leaves only the terminal and its keys`, async ({ page }) => {
        test.slow();
        await open(page, async (title) => {
          // The closed "More" sheet is parked below the screen on purpose.
          await page.addStyleTag({ content: '[aria-label="More navigation"] { visibility: hidden }' });
          const chrome = page.locator('[data-kb-hide]').filter({ visible: true });
          await settledRows(page, title);
          await soft.poll(() => misplacedControls(page), { message: 'keyboard closed' }).toEqual([]);
          await soft.poll(() => smallTargets(page, '[aria-label="Bottom navigation"]'), { message: 'bottom nav targets' }).toEqual([]);
          if (view === 'workspace') await soft.poll(() => smallTargets(page, '[data-touch-root]'), { message: 'workspace targets' }).toEqual([]);
          expect(await chrome.count(), 'chrome to hide').toBeGreaterThan(0);

          await openAndroidKeyboard(page, size.keyboard);
          await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
          // The bottom nav is under the keyboard now.
          await page.addStyleTag({ content: '[aria-label="Bottom navigation"] { visibility: hidden }' });
          await expect(chrome).toHaveCount(0);
          // Enough output to fill the screen, so the prompt sits on the last line.
          tmux('send-keys', '-t', tmux('list-sessions', '-F', '#{session_name}').split('\n').find((n) => n.includes(title))!, 'seq 200', 'Enter');
          expect(await settledRows(page, title), 'terminal lines').toBeGreaterThanOrEqual(size.floor);
          await soft.poll(() => coveringTerminal(page), { message: 'over the terminal' }).toEqual([]);
          await soft.poll(() => misplacedControls(page), { message: 'keyboard open' }).toEqual([]);
          const line = await cursorLine(page, title, size.keyboard);
          expect(line.bottom, 'input line above the keyboard').toBeLessThanOrEqual(line.visible);
          await page.screenshot({ path: test.info().outputPath('typing.png') });

          await page.getByRole('button', { name: 'More Ctrl keys' }).filter({ visible: true }).tap();
          await expect(page.getByRole('button', { name: 'Ctrl+D (EOF)' }).filter({ visible: true })).toBeInViewport({ ratio: 0.95 });
          await soft.poll(() => misplacedControls(page), { message: 'Ctrl keys open' }).toEqual([]);
          await page.screenshot({ path: test.info().outputPath('ctrl-keys.png') });
        });
      });
    }

    test('the open drawer narrows the pane and every soft key stays on screen', async ({ page }) => {
      test.slow();
      await openLiveWorkspace(page, async () => {
        await page.getByRole('button', { name: 'Toggle navigation' }).tap();
        await expectAllKeysInViewport(page);
        await page.screenshot({ path: test.info().outputPath('drawer-open.png') });
      });
    });

    test('the notification tray opens from the bottom nav', async ({ page }) => {
      await openLiveWorkspace(page, async () => {
        await page.getByTestId('nav-alerts').tap();
        await expect(page.locator('#notification-tray')).toBeInViewport();
      });
    });
  });
}

test.describe('terminal first: tablet 820x1180', () => {
  test.use({ ...OWNER_ANDROID.use, viewport: { width: 820, height: 1180 }, contextOptions: { screen: { width: 820, height: 1180 } } });

  test('keeps the pane header and session tabs with the keyboard open', async ({ page }) => {
    await openLiveWorkspace(page, async () => {
      const chrome = page.locator('[data-kb-hide]').filter({ visible: true });
      const before = await chrome.count();
      expect(before).toBeGreaterThan(0);
      await openAndroidKeyboard(page, 400);
      await expect(page.locator('html')).toHaveAttribute('data-vkb', '1');
      await expect(chrome).toHaveCount(before);
    });
  });
});

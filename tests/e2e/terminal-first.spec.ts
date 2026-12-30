// @feature review-queue, mobile-keyboard
/**
 * With the on-screen keyboard open the terminal is the main thing on a phone: a floor of visible lines, more than
 * half of that with any toolbar open, nothing floating over the text, and the input line on screen. Holds for the
 * workspace view and the review-queue session view, at 100% and 67% browser zoom.
 */
import { expect, test, type Page } from '@playwright/test';
import { openLiveDetail, openLiveWorkspace, paneRows, tmux } from './helpers/live-session';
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

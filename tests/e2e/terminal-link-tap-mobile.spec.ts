// @feature terminal:links, terminal:mobile-input
/**
 * A tap on a URL in a touch terminal must offer the link menu (Copy link / Open link), under the ghostty renderer
 * on the owner's Android phone profile (coarse pointer, Android UA, 662px wide, mobile input layer on, soft keyboard modelled open). The touch is a real CDP touch tap; nothing in
 * the page is mocked except window.open, which records what the menu's Open action would have navigated to.
 */
import { test, expect, devices, type Page } from '@playwright/test';
import { execFile } from 'node:child_process';
import * as fs from 'node:fs';
import { promisify } from 'node:util';
import { baseUrl, slotTmp, tmuxSocket } from './helpers/base-url';
import { setFlag } from './helpers/feature-flag';
import { OWNER_ANDROID, OWNER_ANDROID_DPR, openAndroidKeyboard } from './helpers/viewport-profiles';
import { SessionClient } from './helpers/session-client';
import { TerminalPage } from './pages/TerminalPage';

const run = promisify(execFile);
const ONBOARDED_KEY = 'stapler-squad:onboarded';
const URL_IN_PANE = 'https://example.com/some/path';

test.use({ ...devices['Pixel 7'], ...OWNER_ANDROID.use, deviceScaleFactor: OWNER_ANDROID_DPR, permissions: ['clipboard-read', 'clipboard-write'] });
test.setTimeout(120_000);

async function paneSize(term: TerminalPage): Promise<{ cols: number; rows: number }> {
  const socket = tmuxSocket();
  const base = socket ? ['-L', socket] : [];
  const { stdout: names } = await run('tmux', [...base, 'list-sessions', '-F', '#{session_name}']);
  const name = names.split('\n').find((n) => n.includes(term.title));
  const { stdout } = await run('tmux', [...base, 'display-message', '-p', '-t', name!, '#{pane_width} #{pane_height}']);
  const [cols, rows] = stdout.trim().split(' ').map(Number);
  return { cols, rows };
}

let attempt = 0;
async function tapUrl(page: Page, term: TerminalPage) {
  const canvas = page.locator('[data-renderer="ghostty"] canvas').first();
  const box = await canvas.boundingBox();
  if (!box) throw new Error('ghostty canvas has no bounding box');
  const { cols, rows } = await paneSize(term);
  const x = box.x + (box.width / cols) * 4.5;
  // The page's grid can sit one row off tmux's (it scrolls a line when it first draws), so probe the rows near it.
  const paneRow = (await term.paneText()).split('\n').findIndex((line) => line.includes(URL_IN_PANE));
  expect(paneRow).toBeGreaterThanOrEqual(0);
  const urlRow = paneRow + [0, -1, 1][attempt++ % 3];
  const y = box.y + (box.height / rows) * (urlRow + 0.5);
  await page.touchscreen.tap(x, y);
}

test.describe('terminal link tap (ghostty, Pixel 7)', () => {
  let client: SessionClient;
  let title: string;
  let id: string;

  test.beforeEach(async ({ request }) => {
    await setFlag(request, 'mobile_input_layer', true);
    await setFlag(request, 'ghostty_renderer', true);
    client = new SessionClient(baseUrl());
    title = `e2elinktap${Date.now()}`;
    const dir = slotTmp('terminal-link-tap-mobile');
    fs.mkdirSync(dir, { recursive: true });
    id = (await client.createSession({ title, path: dir, program: 'bash' })).id;
    await client.waitForSessionsActive([title]);
  });
  test.afterEach(async () => {
    await client?.deleteSession(id, true).catch(() => undefined);
  });
  test.afterAll(async ({ request }) => {
    await setFlag(request, 'ghostty_renderer', false);
  });

  const SCREENS = {
    'the normal screen': `printf '\\033[2J\\033[H\\n\\n\\n\\n%s' '${URL_IN_PANE}'; sleep 600`,
    // Scrollback first: the alternate screen has none, so a row index that counts the normal screen's scrollback is off.
    'the alternate screen with scrollback behind it': `seq 1 200; printf '\\033[?1049h\\033[2J\\033[5;1H%s' '${URL_IN_PANE}'; sleep 600`,
  };
  for (const [screen, command] of Object.entries(SCREENS)) test(`tapping a URL on ${screen} shows the link menu; Copy link copies it and Open link opens it`, async ({ page }) => {
    const term = new TerminalPage(page, title);
    await page.addInitScript((key) => localStorage.setItem(key, 'true'), ONBOARDED_KEY);
    await page.addInitScript(() => {
      (window as unknown as { __opened: string[] }).__opened = [];
      // The safe opener opens a blank window, then points it at the URL: record the URL it is pointed at.
      window.open = () => {
        const fake = { opener: {}, location: { set href(url: string) { (window as unknown as { __opened: string[] }).__opened.push(url); } } };
        return fake as unknown as Window;
      };
    });
    // The first load persists the flags; the second applies them.
    await term.open(id);
    await page.reload({ waitUntil: 'domcontentloaded' });
    await term.open(id);
    await expect(term.renderer('ghostty')).toBeVisible({ timeout: 20_000 });
    await expect.poll(() => term.promptLine(), { timeout: 20_000 }).toMatch(/[$#>%]\s*$/);
    await term.useShortPrompt();
    await expect.poll(() => term.promptLine()).toBe('$');

    // `sleep` keeps the shell from redrawing a prompt over the URL.
    await term.sendLine(command);
    await expect.poll(async () => (await term.paneText()).trim()).toBe(URL_IN_PANE);
    await term.waitForRenderedText((text) => text.includes(URL_IN_PANE), 'the page draws the URL');

    const menu = page.getByTestId('terminal-link-menu');
    await expect(async () => {
      await tapUrl(page, term);
      await openAndroidKeyboard(page);
      await expect(menu).toBeVisible({ timeout: 1_500 });
    }).toPass({ timeout: 20_000 });
    // The tap must have offered the menu, not navigated.
    expect(await page.evaluate(() => (window as unknown as { __opened: string[] }).__opened)).toEqual([]);

    await page.evaluate(() => navigator.clipboard.writeText(''));
    await menu.getByRole('menuitem', { name: 'Copy link' }).click();
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(URL_IN_PANE);
    await expect(menu).toHaveCount(0);

    await expect(async () => {
      await tapUrl(page, term);
      await expect(menu).toBeVisible({ timeout: 1_500 });
    }).toPass({ timeout: 20_000 });
    await menu.getByRole('menuitem', { name: 'Open link' }).click();
    expect(await page.evaluate(() => (window as unknown as { __opened: string[] }).__opened)).toEqual([URL_IN_PANE]);
  });
});

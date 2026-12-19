// @feature terminal:copy, terminal:links
import { test, expect, type Page } from '@playwright/test';
import * as fs from 'node:fs';
import { baseUrl, slotTmp } from './helpers/base-url';
import { setFlag } from './helpers/feature-flag';
import { SessionClient } from './helpers/session-client';
import { TerminalPage, type RendererKind } from './pages/TerminalPage';

const ONBOARDED_KEY = 'stapler-squad:onboarded';
const URL_IN_PANE = 'https://example.com/docs/a';

test.use({ permissions: ['clipboard-read', 'clipboard-write'] });
test.setTimeout(120_000);

async function newSession(label: string) {
  const client = new SessionClient(baseUrl());
  const title = `e2esel${label}${Date.now()}`;
  const dir = slotTmp('terminal-selection-popover');
  fs.mkdirSync(dir, { recursive: true });
  const session = await client.createSession({ title, path: dir, program: 'bash' });
  await client.waitForSessionsActive([title]);
  return { client, title, id: session.id };
}

async function openShell(page: Page, term: TerminalPage, id: string) {
  await page.addInitScript((key) => localStorage.setItem(key, 'true'), ONBOARDED_KEY);
  await page.addInitScript(() => {
    (window as unknown as { __opened: unknown[][] }).__opened = [];
    window.open = (...args: unknown[]) => ((window as unknown as { __opened: unknown[][] }).__opened.push(args), null);
  });
  // The first load persists the flag; the second applies it.
  await term.open(id);
  await page.reload({ waitUntil: 'domcontentloaded' });
  await term.open(id);
  await expect.poll(() => term.promptLine(), { message: 'shell prompt', timeout: 20_000 }).toMatch(/[$#>%]\s*$/);
  // tmux having the prompt does not mean the page has drawn it; under load a page can stay stale or blank.
  await term.waitForRenderedText((text) => /[$#>%]$/.test(text.trim()), 'the page draws the shell prompt');
  await term.useShortPrompt();
  await expect.poll(() => term.promptLine()).toBe('$');
  await term.waitForRenderedText((text) => text.trimEnd().split('\n').pop()?.trim() === '$', 'the page draws the short prompt');
}

/**
 * Leaves the wrapped URL as the only text in the terminal, so selecting everything selects one whole URL
 * (the only selection that is offered a link). The alternate screen has no scrollback or prompt, and
 * `sleep` keeps the shell from printing the next prompt. Row 5, because ghostty's drag can miss the top row.
 */
async function showOnlyUrl(term: TerminalPage) {
  await term.sendLine(`printf '\\033[?1049h\\033[2J\\033[5;1H%s' '(${URL_IN_PANE}).'; sleep 600`);
  await expect.poll(async () => (await term.paneText()).trim()).toBe(`(${URL_IN_PANE}).`);
}

/** The clipboard outlives a test within one worker's browser, so a copy assertion must start from empty. */
const clearClipboard = (page: Page) => page.evaluate(() => navigator.clipboard.writeText(''));

/**
 * Drags from near the bottom-right of the grid up to its top-left, selecting every row with text like a user would.
 * It starts low to miss the connection toolbar over the grid's top edge, but 48px above the bottom edge to
 * miss the floating "Keyboard shortcuts (?)" button over its bottom-right corner; the rows below are empty.
 */
async function selectVisibleText(page: Page, term: TerminalPage, renderer: RendererKind) {
  if (renderer === 'xterm') {
    // A bare drag does not select in xterm under the harness; the context menu's Select All is the user-visible equivalent.
    const selectAll = page.getByRole('menuitem', { name: 'Select All' });
    // A retried attempt can find the menu still open, where it would intercept the right-click.
    if (!(await selectAll.isVisible())) await term.surface().click({ button: 'right', position: { x: 40, y: 40 } });
    await selectAll.click();
    return;
  }
  const box = await term.surface().locator('canvas, .xterm-screen').first().boundingBox();
  if (!box) throw new Error('terminal grid has no bounding box');
  await page.mouse.move(box.x + box.width - 2, box.y + box.height - 48);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 8 });
  await page.mouse.move(box.x + 1, box.y + 1, { steps: 8 });
  await page.mouse.up();
}

/**
 * Selects the visible text until the popover shows `button`. A single drag is not reliable on a loaded
 * runner: ghostty can drop the pointer events or clear the selection on a redraw, so the drag is retried.
 */
async function selectUrl(page: Page, term: TerminalPage, renderer: RendererKind, button = 'Open link') {
  await expect(async () => {
    await selectVisibleText(page, term, renderer);
    await expect(page.getByTestId('terminal-selection-popover').getByRole('button', { name: button })).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 20_000 });
}

for (const renderer of ['xterm', 'ghostty'] as RendererKind[]) {
  test.describe(`terminal selection popover (${renderer})`, () => {
    let ctx: Awaited<ReturnType<typeof newSession>>;

    test.beforeEach(async ({ request }) => {
      await setFlag(request, 'ghostty_renderer', renderer === 'ghostty');
      ctx = await newSession(renderer);
    });
    test.afterEach(async () => {
      await ctx?.client.deleteSession(ctx.id, true).catch(() => undefined);
    });
    test.afterAll(async ({ request }) => {
      await setFlag(request, 'ghostty_renderer', false);
    });

    test('a URL selection offers Open link, Copy link and Copy, copies the clean URL, and leaves one popover that Escape and an outside click remove', async ({ page }) => {
      const term = new TerminalPage(page, ctx.title);
      await openShell(page, term, ctx.id);
      await showOnlyUrl(term);
      const popover = page.getByTestId('terminal-selection-popover');

      // Retried: the browser terminal can still be drawing what the tmux pane already shows.
      await selectUrl(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await expect(popover.getByRole('button', { name: 'Copy link' })).toBeVisible();
      await expect(popover.getByRole('button', { name: 'Copy selected text' })).toBeVisible();

      await clearClipboard(page);
      await popover.getByRole('button', { name: 'Copy link' }).click();
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(URL_IN_PANE);
      await expect(popover).toHaveCount(0);

      await selectUrl(page, term, renderer);
      await popover.getByRole('button', { name: 'Open link' }).click();
      const opened = await page.evaluate(() => (window as unknown as { __opened: unknown[][] }).__opened);
      expect(opened).toEqual([[`${URL_IN_PANE}`, '_blank', 'noopener,noreferrer']]);
      await expect(popover).toHaveCount(0);

      await selectUrl(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await page.keyboard.press('Escape');
      await expect(popover).toHaveCount(0);

      // Escape reaches the shell and echoes "^[", so this selection is no longer a bare URL: no Open link.
      await selectUrl(page, term, renderer, 'Copy selected text');
      await expect(popover).toHaveCount(1);
      await page.mouse.click(2, 2);
      await expect(popover).toHaveCount(0);
    });

    test('a selection that only contains a URL offers Copy alone, which copies the raw selection', async ({ page }) => {
      const term = new TerminalPage(page, ctx.title);
      await openShell(page, term, ctx.id);
      const line = `plain words only ${URL_IN_PANE}`;
      // The blank lines keep the text off the top row, which ghostty's drag can miss.
      await term.sendLine(`clear; printf '\\n\\n\\n\\n'; echo ${line}`);
      // A whole-line match: the typed command also contains `line`.
      await expect.poll(async () => (await term.paneText()).split('\n')).toContain(line);
      await term.waitForRenderedText((text) => text.split('\n').some((row) => row.trim() === line), 'the page draws the line');
      const popover = page.getByTestId('terminal-selection-popover');
      const copy = popover.getByRole('button', { name: 'Copy selected text' });

      // Retried: the browser terminal can still be drawing what the tmux pane already shows.
      await expect(async () => {
        await selectVisibleText(page, term, renderer);
        await expect(copy).toBeVisible({ timeout: 1_000 });
        await expect(popover.getByRole('button', { name: 'Open link' })).toHaveCount(0, { timeout: 1_000 });
        await expect(popover.getByRole('button', { name: 'Copy link' })).toHaveCount(0, { timeout: 1_000 });
        await clearClipboard(page);
        await copy.click({ timeout: 1_000 });
        expect(await page.evaluate(() => navigator.clipboard.readText())).toContain(line);
      }).toPass({ timeout: 20_000 });
      await expect(popover).toHaveCount(0);
    });
  });
}

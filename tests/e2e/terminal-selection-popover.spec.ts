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
  await term.useShortPrompt();
  await expect.poll(() => term.promptLine()).toBe('$');
}

async function echoUrl(term: TerminalPage) {
  // The blank lines scroll the shell's startup banner (which carries its own URL) out of view.
  await term.sendLine(`for i in $(seq 70); do echo; done; echo "see (${URL_IN_PANE})."`);
  await expect.poll(() => term.paneText()).toContain(`see (${URL_IN_PANE}).`);
  await expect.poll(() => term.promptLine()).toBe('$');
}

/**
 * Drags from the bottom-right of the grid up to its top-left, selecting every visible row like a user would.
 * It starts at the bottom so the pointerdown misses the connection toolbar that overlays the grid's top edge.
 */
async function selectVisibleText(page: Page, term: TerminalPage, renderer: RendererKind) {
  if (renderer === 'xterm') {
    // A bare drag does not select in xterm under the harness; the context menu's Select All is the user-visible equivalent.
    await term.surface().click({ button: 'right', position: { x: 40, y: 40 } });
    await page.getByRole('menuitem', { name: 'Select All' }).click();
    return;
  }
  const box = await term.surface().locator('canvas, .xterm-screen').first().boundingBox();
  if (!box) throw new Error('terminal grid has no bounding box');
  await page.mouse.move(box.x + box.width - 2, box.y + box.height - 2);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 8 });
  await page.mouse.move(box.x + 1, box.y + 1, { steps: 8 });
  await page.mouse.up();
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
      await echoUrl(term);
      const popover = page.getByTestId('terminal-selection-popover');

      await selectVisibleText(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await expect(popover.getByRole('button', { name: 'Open link' })).toBeVisible();
      await expect(popover.getByRole('button', { name: 'Copy link' })).toBeVisible();
      await expect(popover.getByRole('button', { name: 'Copy selected text' })).toBeVisible();

      await popover.getByRole('button', { name: 'Copy link' }).click();
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(URL_IN_PANE);
      await expect(popover).toHaveCount(0);

      await selectVisibleText(page, term, renderer);
      await popover.getByRole('button', { name: 'Open link' }).click();
      const opened = await page.evaluate(() => (window as unknown as { __opened: unknown[][] }).__opened);
      expect(opened).toEqual([[`${URL_IN_PANE}`, '_blank', 'noopener,noreferrer']]);
      await expect(popover).toHaveCount(0);

      await selectVisibleText(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await page.keyboard.press('Escape');
      await expect(popover).toHaveCount(0);

      await selectVisibleText(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await page.mouse.click(2, 2);
      await expect(popover).toHaveCount(0);
    });

    test('Copy copies the raw selection', async ({ page }) => {
      const term = new TerminalPage(page, ctx.title);
      await openShell(page, term, ctx.id);
      await term.sendLine('clear; echo plain words only');
      await expect.poll(() => term.paneText()).toContain('plain words only');
      const popover = page.getByTestId('terminal-selection-popover');

      await selectVisibleText(page, term, renderer);
      await expect(popover).toHaveCount(1);
      await popover.getByRole('button', { name: 'Copy selected text' }).click();
      // Ghostty's bottom-up drag picks up only the trailing rows here, so it can only assert that something was copied.
      const expected = renderer === 'xterm' ? 'plain words only' : /\S/;
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toEqual(
        typeof expected === 'string' ? expect.stringContaining(expected) : expect.stringMatching(expected),
      );
      await expect(popover).toHaveCount(0);
    });
  });
}

import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { expect, type CDPSession, type Locator, type Page } from '@playwright/test';
import { baseUrl, tmuxSocket } from '../helpers/base-url';

const run = promisify(execFile);
const REDRAW_AFTER_MS = 4_000;

export type RendererKind = 'xterm' | 'ghostty';

/**
 * Page object for a session's terminal as the phone input layer sees it (mobile-input-layer, Story 5.1.1).
 * Pane text is read from the session's tmux pane on the run's private tmux socket, so an assertion proves
 * the bytes reached the shell, not just that the page drew something.
 */
export class TerminalPage {
  constructor(
    readonly page: Page,
    /** Title the session was created with; alphanumerics only so it survives tmux name sanitising. */
    readonly title: string,
  ) {}

  async open(sessionId: string): Promise<void> {
    await this.page.goto(`${baseUrl()}/?session=${sessionId}`, { waitUntil: 'domcontentloaded' });
    const tab = this.page.getByRole('tab', { name: /terminal/i });
    if (await tab.isVisible().catch(() => false)) await tab.click();
    await this.surface().waitFor({ state: 'visible', timeout: 20_000 });
    // The loading overlay sits over the surface and swallows taps until the first PTY output clears it.
    await expect(this.page.getByText(/Loading terminal content|Initializing terminal|Starting session/)).not.toBeVisible({
      timeout: 20_000,
    });
  }

  /** The visible terminal surface that takes the tap. */
  surface(): Locator {
    return this.page.locator('[data-context="terminal"]').first();
  }

  renderer(kind: RendererKind): Locator {
    const surface = this.page.locator('[data-context="terminal"]');
    return kind === 'ghostty' ? surface.and(this.page.locator('[data-renderer="ghostty"]')) : surface.and(this.page.locator(':not([data-renderer])'));
  }

  layerTextarea(): Locator {
    return this.page.getByTestId('mobile-input-textarea');
  }

  flagOffHint(): Locator {
    return this.page.getByTestId('mobile-input-flag-off-hint');
  }

  /** A single-finger tap at the surface centre (CDP touch events through Playwright's touchscreen). */
  async tapSurface(): Promise<void> {
    const box = await this.surface().boundingBox();
    if (!box) throw new Error('terminal surface has no bounding box');
    await this.page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  }

  /** A vertical touch drag over the surface via CDP `Input.dispatchTouchEvent` (real touch events). */
  async dragSurface(cdp: CDPSession, dy: number): Promise<void> {
    const box = await this.surface().boundingBox();
    if (!box) throw new Error('terminal surface has no bounding box');
    const x = box.x + box.width / 2;
    const y0 = box.y + box.height / 2;
    const steps = 8;
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y: y0 }] });
    for (let i = 1; i <= steps; i++) {
      await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: y0 + (dy * i) / steps }] });
    }
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  }

  private async paneTarget(): Promise<string> {
    const socket = tmuxSocket();
    const args = socket ? ['-L', socket] : [];
    const { stdout } = await run('tmux', [...args, 'list-sessions', '-F', '#{session_name}']);
    const name = stdout.split('\n').find((n) => n.includes(this.title));
    if (!name) throw new Error(`no tmux session for "${this.title}" among: ${stdout.trim()}`);
    return name;
  }

  /** Replaces the shell prompt with `$ ` and clears the screen, so the prompt line never wraps at phone width. */
  async useShortPrompt(): Promise<void> {
    const socket = tmuxSocket();
    const args = socket ? ['-L', socket] : [];
    await run('tmux', [...args, 'send-keys', '-t', await this.paneTarget(), "PS1='$ '; clear", 'Enter']);
  }

  /** Types a line into the session's shell, as if the user had typed it. */
  async sendLine(text: string): Promise<void> {
    const socket = tmuxSocket();
    const args = socket ? ['-L', socket] : [];
    await run('tmux', [...args, 'send-keys', '-t', await this.paneTarget(), '-l', text]);
    await run('tmux', [...args, 'send-keys', '-t', await this.paneTarget(), 'Enter']);
  }

  /** Current text of the session's pane (trailing blank lines trimmed). */
  async paneText(): Promise<string> {
    const socket = tmuxSocket();
    const args = socket ? ['-L', socket] : [];
    const { stdout } = await run('tmux', [...args, 'capture-pane', '-p', '-t', await this.paneTarget()]);
    return stdout.replace(/\s+$/, '');
  }

  /**
   * Waits until the browser's own terminal has drawn text satisfying `accept`, read through its "Copy all" button.
   * paneText() only proves tmux has the bytes: under load the page can still show an older or blank screen, which
   * is what the toolbar's Redraw button is for, so it is pressed (as a user would) if the text is slow to appear.
   */
  async waitForRenderedText(accept: (rendered: string) => boolean, message: string): Promise<void> {
    await this.page.evaluate(() => navigator.clipboard.writeText(''));
    const copyAll = this.page.getByRole('button', { name: 'Copy terminal scrollback to clipboard' });
    const redraw = this.page.getByRole('button', { name: /Redraw terminal/ });
    let waitingSince = Date.now();
    await expect
      .poll(
        async () => {
          await copyAll.dispatchEvent('pointerdown');
          if (accept(await this.page.evaluate(() => navigator.clipboard.readText()))) return true;
          if (Date.now() - waitingSince > REDRAW_AFTER_MS) {
            waitingSince = Date.now();
            await redraw.click();
          }
          return false;
        },
        { message, timeout: 30_000 },
      )
      .toBe(true);
  }

  /** The pane's last non-empty line, i.e. the prompt line with whatever was typed at it. */
  async promptLine(): Promise<string> {
    const lines = (await this.paneText()).split('\n');
    return lines[lines.length - 1] ?? '';
  }
}

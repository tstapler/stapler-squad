// @feature terminal-render, session-stream-terminal
import { FEATURE_CATALOG } from '../../../web-app/src/lib/features';
const _features = [FEATURE_CATALOG['terminal-render']] as const;
/**
 * Full-cycle tmux roundtrip integration tests.
 *
 * These tests exercise the COMPLETE path from browser input to PTY output:
 *
 *   Browser keyboard → xterm.js helper textarea
 *     → WebSocket (StreamTerminal RPC)
 *     → Go session service
 *     → tmux send-keys
 *     → PTY / bash process
 *     → tmux output buffer
 *     → control-mode / capture-pane
 *     → WebSocket back to browser
 *     → xterm.js write()
 *     → terminal rendered in DOM/canvas
 *
 * Scenarios covered:
 *   1. Echo roundtrip   — type a command, verify output appears in tmux pane
 *   2. TUI rendering    — run `top -b -n 1` and verify the screen fills correctly
 *   3. Large scrollback — `seq 1 2000` stresses the buffer and dimension cache;
 *                         we measure render latency and verify the terminal
 *                         remains responsive afterward
 *
 * Prerequisites:
 *   - the isolated server from global-setup (or TEST_SERVER_URL)
 *   - tmux installed and on PATH
 *
 * The suite skips only when tmux is missing or the server refuses the connection; any other
 * CreateSession failure fails it.
 *
 * Run:
 *   npx playwright test terminal-stress/tmux-roundtrip --project chromium
 */

import { test, expect, Page } from '@playwright/test';
import { execFile } from 'child_process';
import { promisify } from 'util';
import * as fs from 'fs';
import { baseUrl, tmuxSocket } from '../helpers/base-url';
import { TerminalPage } from '../pages/TerminalPage';

const execFilePromise = promisify(execFile);

const BASE_URL = baseUrl();

// ─── tmux helpers ─────────────────────────────────────────────────────────────

/** Runs tmux against the test server's private socket (the default server only without global-setup). */
function tmux(args: string[], timeout: number) {
  const socket = tmuxSocket();
  return execFilePromise('tmux', [...(socket ? ['-L', socket] : []), ...args], { timeout });
}

const TMUX_PREFIX = 'staplersquad_';

/**
 * Derive the tmux session name from the stapler-squad session title.
 * Mirrors Go logic in session/tmux/tmux.go:ToStaplerSquadTmuxName.
 */
function tmuxName(title: string): string {
  return TMUX_PREFIX + title.replace(/\s+/g, '').replace(/\./g, '_');
}

/**
 * Read the current pane contents of a tmux session (up to historyLines back).
 * Returns empty string if tmux or the session is unavailable.
 */
async function captureTmuxPane(session: string, historyLines = 2000): Promise<string> {
  try {
    const { stdout } = await tmux(['capture-pane', '-p', '-t', session, '-S', `-${historyLines}`], 5000);
    return stdout;
  } catch {
    return '';
  }
}

/**
 * Poll until a tmux session exists or the timeout elapses.
 * Returns true if the session appeared before the deadline.
 */
async function waitForTmuxSession(session: string, timeoutMs = 15_000): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      await tmux(['has-session', '-t', session], 2000);
      return true;
    } catch {
      await sleep(300);
    }
  }
  return false;
}

// ─── ConnectRPC API helpers ───────────────────────────────────────────────────

/** Create a bash session via the ConnectRPC JSON API. Returns the session ID. */
async function createBashSession(title: string): Promise<string> {
  const res = await fetch(`${BASE_URL}/api/session.v1.SessionService/CreateSession`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Connect-Protocol-Version': '1',
    },
    body: JSON.stringify({ title, path: '/tmp', program: 'bash' }),
    signal: AbortSignal.timeout(10_000),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => '');
    throw new Error(`CreateSession failed: HTTP ${res.status} — ${body}`);
  }
  const data = (await res.json()) as { session?: { id: string } };
  const id = data.session?.id;
  if (!id) throw new Error('CreateSession returned no session ID');
  return id;
}

/** Delete a session (best-effort cleanup). */
async function deleteSession(id: string): Promise<void> {
  const res = await fetch(`${BASE_URL}/api/session.v1.SessionService/DeleteSession`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Connect-Protocol-Version': '1',
    },
    body: JSON.stringify({ id }),
    signal: AbortSignal.timeout(5000),
  }).catch(() => undefined);
  if (!res?.ok) console.warn(`DeleteSession ${id} failed: ${res ? `HTTP ${res.status}` : 'no response'}`);
}

// ─── Browser helpers ──────────────────────────────────────────────────────────

/**
 * Focus the xterm.js hidden input and type text, then press Enter.
 */
async function typeInTerminal(page: Page, text: string, pressEnter = true): Promise<void> {
  await new TerminalPage(page, '').surface().click({ force: true });
  await page.getByRole('textbox', { name: 'Terminal input' }).focus();
  await page.keyboard.type(text, { delay: 30 });
  if (pressEnter) await page.keyboard.press('Enter');
}

/**
 * A command that prints `<head><tail>`. The two halves are separate arguments so the marker never
 * appears in the echoed command line, only in the command's output.
 */
const printMarker = (head: string, tail: string) => `printf '%s%s\\n' '${head}' '${tail}'`;

/**
 * Count the number of visible xterm rows that contain non-whitespace content.
 * Works with the DOM renderer; returns 0 when WebGL is active (canvas-only).
 */
async function countRenderedRows(page: Page): Promise<number> {
  return page.evaluate(() => {
    const rows = Array.from(document.querySelectorAll('.xterm-rows > div'));
    return rows.filter(r => (r.textContent || '').trim().length > 0).length;
  });
}

/**
 * Read all visible text from xterm.js DOM rows.
 * Only works with the DOM renderer (chromium-dom project); returns '' with WebGL.
 */
async function readRenderedText(page: Page): Promise<string> {
  return page.evaluate(() => {
    const rows = Array.from(document.querySelectorAll('.xterm-rows > div'));
    return rows.map(r => r.textContent || '').join('\n');
  });
}

/**
 * Return the column count xterm reports: screen width over cell width, read from the helper
 * textarea that xterm sizes to the cursor cell. Works with any renderer.
 * Returns 0 while it cannot be measured (mid-relayout), so polls can retry.
 */
async function readXtermCols(page: Page): Promise<number> {
  return page.evaluate(() => {
    const screen = document.querySelector('.xterm-screen') as HTMLElement | null;
    const input = document.querySelector('.xterm-helper-textarea') as HTMLTextAreaElement | null;
    const cellWidth = parseFloat(input?.style.width ?? '');
    if (!screen || !(cellWidth > 0)) return 0;
    return Math.round(screen.getBoundingClientRect().width / cellWidth);
  });
}

async function measureXtermCols(page: Page): Promise<number> {
  const cols = await readXtermCols(page);
  expect(cols, 'could not measure xterm columns').toBeGreaterThan(0);
  return cols;
}

/** The tmux pane follows xterm's width, within 2 columns of rounding (scrollbar). */
async function expectPtyWidthToMatchXterm(page: Page, session: string): Promise<void> {
  await expect
    .poll(
      async () => {
        const { stdout } = await tmux(['display-message', '-p', '-t', session, '#{pane_width}'], 3000);
        const cols = await readXtermCols(page);
        return cols ? Math.abs(parseInt(stdout, 10) - cols) : Infinity;
      },
      { message: 'PTY width diverged from xterm width — TIOCSWINSZ may not have fired', timeout: 10_000 },
    )
    .toBeLessThanOrEqual(2);
}

/**
 * Snapshot JS heap size (Chrome only; 0 in other browsers).
 */
async function heapSize(page: Page): Promise<number> {
  return page.evaluate(() => (performance as any).memory?.usedJSHeapSize ?? 0);
}

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));

// ─── test suite ──────────────────────────────────────────────────────────────

test.describe('tmux roundtrip: full-cycle terminal integration', () => {
  // Unique title per test run so parallel runs don't collide.
  const RUN_ID = Date.now();
  let sessionId = '';
  let sessionTitle = '';
  let tmuxSession = '';
  let skipReason = '';

  test.beforeAll(async () => {
    test.setTimeout(45_000);
    // Guard 1: tmux must be installed
    try {
      await execFilePromise('tmux', ['-V'], { timeout: 3000 });
    } catch {
      skipReason = 'tmux not found on PATH';
      return;
    }

    // Guard 2: stapler-squad server must be reachable
    sessionTitle = `e2e-roundtrip-${RUN_ID}`;
    try {
      sessionId = await createBashSession(sessionTitle);
    } catch (err) {
      // Only "nothing is listening" skips; a reset, timeout or HTTP error is a real failure.
      if ((err as { cause?: { code?: string } }).cause?.code !== 'ECONNREFUSED') throw err;
      skipReason = `Server unavailable: ${err}`;
      return;
    }
    tmuxSession = tmuxName(sessionTitle);

    if (!(await waitForTmuxSession(tmuxSession))) {
      await deleteSession(sessionId);
      sessionId = '';
      throw new Error(`tmux session "${tmuxSession}" never appeared after 15s`);
    }
  });

  test.afterAll(async () => {
    if (sessionId) {
      await deleteSession(sessionId);
      sessionId = '';
    }
  });

  // Helper: skip if beforeAll detected an issue
  function checkSkip() {
    if (skipReason) {
      test.skip(true, skipReason);
    }
  }

  // ── 1. Echo roundtrip ───────────────────────────────────────────────────────

  test('echo roundtrip: command output appears in tmux pane within 3s', async ({ page }) => {
    checkSkip();
    test.setTimeout(60_000);

    const marker = `echo-ok-${RUN_ID}`;

    await new TerminalPage(page, sessionTitle).open(sessionId);

    // Send a printf that emits a unique marker string
    await typeInTerminal(page, printMarker('echo-ok-', `${RUN_ID}`));

    // Poll tmux pane for the marker — this exercises the FULL loop
    const deadline = Date.now() + 8_000;
    let found = false;
    while (Date.now() < deadline) {
      const pane = await captureTmuxPane(tmuxSession);
      if (pane.includes(marker)) {
        found = true;
        break;
      }
      await sleep(200);
    }

    // Screenshot regardless of outcome (stored in test-results/)
    fs.mkdirSync('test-results', { recursive: true });
    await page.screenshot({ path: `test-results/roundtrip-echo-${RUN_ID}.png` });

    expect(
      found,
      `Marker "${marker}" never appeared in tmux capture-pane output — ` +
      'the browser→tmux→browser loop may be broken',
    ).toBe(true);

    console.log(`✅ Echo roundtrip: marker "${marker}" confirmed in tmux pane`);
  });

  // ── 2. TUI rendering ────────────────────────────────────────────────────────

  test('TUI rendering: top -b -n 1 fills terminal with structured output', async ({ page }, testInfo) => {
    checkSkip();
    test.setTimeout(60_000);

    await new TerminalPage(page, sessionTitle).open(sessionId);

    // Clear the pane so we get a clean baseline
    await typeInTerminal(page, 'clear');
    await sleep(500);

    // Run top in batch mode (non-interactive, one iteration)
    const tuiMarker = `top-done-${RUN_ID}`;
    await typeInTerminal(page, `top -b -n 1 | head -20 && ${printMarker('top-done-', `${RUN_ID}`)}`);

    // Wait for marker to appear in tmux — proves top completed and output arrived
    const deadline = Date.now() + 15_000;
    let found = false;
    let topOutput = '';
    while (Date.now() < deadline) {
      const pane = await captureTmuxPane(tmuxSession);
      if (pane.includes(tuiMarker)) {
        found = true;
        topOutput = pane;
        break;
      }
      await sleep(300);
    }

    await page.screenshot({ path: `test-results/roundtrip-tui-${RUN_ID}.png` });

    expect(found, `TUI marker "${tuiMarker}" never appeared — top may have failed`).toBe(true);
    expect(topOutput, 'pane has no top header').toMatch(/load average:|^Tasks:/m);

    // With the DOM renderer (chromium-dom project), assert that text actually
    // appears in .xterm-rows — proving the browser rendered the output, not just
    // that tmux received it. WebGL draws to a canvas, so other projects stop at tmux.
    if (testInfo.project.name === 'chromium-dom') {
      await expect
        .poll(() => countRenderedRows(page), {
          message: 'xterm DOM rows are empty — terminal may not have rendered TUI output',
        })
        .toBeGreaterThan(3);
      const renderedText = await readRenderedText(page);
      console.log(`  xterm DOM text sample: ${renderedText.slice(0, 120).replace(/\n/g, ' ↵ ')}`);
    }
  });

  // ── 3. Large scrollback ─────────────────────────────────────────────────────

  test('large scrollback: seq 1 2000 completes and terminal stays responsive', async ({ page }) => {
    checkSkip();
    test.setTimeout(90_000);

    await new TerminalPage(page, sessionTitle).open(sessionId);
    await typeInTerminal(page, 'clear');
    await sleep(500);

    const scrollbackMarker = `scrollback-done-${RUN_ID}`;
    const heapBefore = await heapSize(page);

    // Generate 2000 lines of sequential output
    console.log('  Sending seq 1 2000 …');
    const t0 = Date.now();
    await typeInTerminal(page, `seq 1 2000 && ${printMarker('scrollback-done-', `${RUN_ID}`)}`);

    // Wait for the marker (confirms all 2000 lines were flushed through)
    const deadline = Date.now() + 30_000;
    let found = false;
    while (Date.now() < deadline) {
      const pane = await captureTmuxPane(tmuxSession, 3000);
      if (pane.includes(scrollbackMarker)) {
        found = true;
        break;
      }
      await sleep(400);
    }
    const renderMs = Date.now() - t0;

    const heapAfter = await heapSize(page);
    const heapGrowthMB = heapBefore > 0 ? (heapAfter - heapBefore) / (1024 * 1024) : -1;

    console.log(`  seq 1 2000 + marker round-trip: ${renderMs}ms`);
    if (heapBefore > 0) {
      console.log(`  JS heap growth: ${heapGrowthMB.toFixed(1)} MB`);
    }

    await page.screenshot({ path: `test-results/roundtrip-scrollback-${RUN_ID}.png` });

    expect(found, 'scrollback marker never appeared — seq may have hung or WS disconnected').toBe(true);

    // Terminal must still be responsive after a 2000-line burst
    const responsiveMarker = `responsive-${RUN_ID}`;
    await typeInTerminal(page, printMarker('responsive-', `${RUN_ID}`));
    await expect
      .poll(() => captureTmuxPane(tmuxSession), {
        message: 'Terminal is unresponsive after large scrollback — possible hang or disconnect',
        timeout: 8_000,
      })
      .toContain(responsiveMarker);

    console.log('✅ Large scrollback: terminal remained responsive after 2000 lines');

    // Soft assertion: heap growth under 50 MB (informational, not blocking)
    if (heapBefore > 0 && heapGrowthMB > 50) {
      console.warn(`⚠️ JS heap grew ${heapGrowthMB.toFixed(1)} MB during scrollback — investigate memory retention`);
    }
  });

  // ── 4. Window resize ────────────────────────────────────────────────────────

  test('window resize: PTY dimensions update when viewport changes size', async ({ page }) => {
    checkSkip();
    test.setTimeout(60_000);

    await new TerminalPage(page, sessionTitle).open(sessionId);

    // Measure initial column count
    const colsBefore = await measureXtermCols(page);
    console.log(`  Initial xterm cols: ${colsBefore}`);

    // 600px, not a fraction of the desktop width: at 768px the layout is single-pane and the terminal
    // is wider than it is beside the desktop nav and session list.
    const viewport = page.viewportSize();
    const narrowWidth = 600;
    await page.setViewportSize({ width: narrowWidth, height: viewport?.height ?? 720 });

    await expect
      .poll(async () => (await readXtermCols(page)) || Infinity, {
        timeout: 10_000,
        message: `Cols did not decrease from ${colsBefore} after viewport shrink — ResizeObserver may not have fired`,
      })
      .toBeLessThan(colsBefore);
    await expectPtyWidthToMatchXterm(page, tmuxSession);
    const colsAfterShrink = await measureXtermCols(page);
    console.log(`  Cols after shrink to ${narrowWidth}px: ${colsAfterShrink}`);

    // Restore original viewport
    await page.setViewportSize({ width: viewport?.width ?? 1280, height: viewport?.height ?? 720 });
    await expect.poll(() => readXtermCols(page), { timeout: 10_000 }).toBeGreaterThan(colsAfterShrink);
    await expectPtyWidthToMatchXterm(page, tmuxSession);

    const colsAfterRestore = await measureXtermCols(page);
    console.log(`  Cols after restore to ${viewport?.width ?? 1280}px: ${colsAfterRestore}`);

    // Verify PTY received the new dimensions via tmux — `tput cols` reports what
    // the PTY thinks the width is (matches the TIOCSWINSZ ioctl sent by the server)
    const resizeMarker = `resize-${RUN_ID}`;
    await typeInTerminal(page, `printf 'cols=%s\\n' "$(tput cols)" && ${printMarker('resize-', `${RUN_ID}`)}`);
    const deadline = Date.now() + 8_000;
    let paneOutput = '';
    while (Date.now() < deadline) {
      paneOutput = await captureTmuxPane(tmuxSession);
      if (paneOutput.includes(resizeMarker)) break;
      await sleep(200);
    }

    await page.screenshot({ path: `test-results/roundtrip-resize-${RUN_ID}.png` });

    expect(paneOutput.includes(resizeMarker), 'resize marker never appeared in tmux pane').toBe(true);

    // After restore the PTY col count should match (or be very close to) xterm's col count
    const match = paneOutput.match(/cols=(\d+)/);
    expect(match, 'tput cols output missing from pane').not.toBeNull();
    const ptyColsAfterRestore = parseInt(match![1], 10);
    console.log(`  PTY cols (tput cols): ${ptyColsAfterRestore}, xterm cols: ${colsAfterRestore}`);
    expect(
      Math.abs(ptyColsAfterRestore - colsAfterRestore),
      `PTY width (${ptyColsAfterRestore}) diverged from xterm width (${colsAfterRestore}) after resize — TIOCSWINSZ may not have fired`,
    ).toBeLessThanOrEqual(2); // allow 2-col tolerance for rounding

    console.log('✅ Window resize: PTY dimensions updated correctly');
  });
});

// @feature website-demos
import { describe, expect, test } from 'bun:test';
import * as fs from 'fs';
import * as path from 'path';
import { DEMO_MARKER, assertDemoServer } from '../guard';
import { readParts } from '../manifest';
import { caption, ensureFlags, readClipMaxDurationMs, recordClip, recordShotList, type RecordEnv } from '../recorder';
import type { ClipSpec, ShotListSpec } from '../scene';
import { demoFetch, fakeBrowser, tmpDir } from './helpers';

const env = (outDir: string, extra: Partial<RecordEnv> = {}): RecordEnv => ({ outDir, commit: 'C', clipMaxDurationMs: 60_000, fetchFn: demoFetch(), ...extra });
const okClip = (extra: Partial<ClipSpec> = {}): ClipSpec => ({
  name: 'demo',
  title: 'Demo',
  scenes: async (page, clip) => {
    await clip.ready();
    await caption(page, 'Approve the push', 1);
  },
  ...extra,
});

describe('recordClip', () => {
  test('records the clip, transcript, DOM dump, poster and a recorded manifest part', async () => {
    const out = tmpDir();
    const { browser } = fakeBrowser();
    await recordClip(browser, 'http://localhost:1', okClip(), env(out));
    expect(fs.existsSync(path.join(out, 'demo.webm'))).toBe(true);
    expect(JSON.parse(fs.readFileSync(path.join(out, 'demo.transcript.json'), 'utf8'))[0].text).toBe('Approve the push');
    expect(fs.readFileSync(path.join(out, 'dom-text', 'demo.txt'), 'utf8')).toContain('Six agents');
    const rows = readParts(out);
    expect(rows.map((r) => `${r.name}:${r.format}:${r.status}`)).toEqual(['demo:webm:recorded', 'demo-poster:png:recorded']);
    expect(rows[0]).toMatchObject({ attempts: 1, themeId: 'grimdark', src: 'clips/demo.webm' });
  });

  test('the DOM text dump keeps what was on screen at each caption, not only at the end', async () => {
    const out = tmpDir();
    const { browser, page } = fakeBrowser();
    let screen = '';
    const evaluate = page.evaluate;
    page.evaluate = async (fn: (...a: unknown[]) => unknown, arg?: unknown) => (String(fn).includes('innerText') ? screen : evaluate(fn, arg));
    const clip = okClip({
      scenes: async (p, c) => {
        await c.ready();
        screen = 'first screen /home/someone';
        await caption(p, 'One', 1);
        screen = 'second screen';
        await caption(p, 'Two', 1);
        screen = 'final screen';
      },
    });
    await recordClip(browser, 'http://localhost:1', clip, env(out));
    expect(fs.readFileSync(path.join(out, 'dom-text', 'demo.txt'), 'utf8')).toBe('first screen /home/someone\nsecond screen\nfinal screen');
  });

  test('a wrong theme throws the documented message, is not retried and leaves a fatal marker and a failed row', async () => {
    const out = tmpDir();
    const { browser, calls } = fakeBrowser({ background: 'rgb(15, 17, 23)' });
    await expect(recordClip(browser, 'http://localhost:1', okClip(), env(out))).rejects.toThrow('expected theme class grimdark, got clean');
    expect(calls.contexts).toBe(1);
    expect(fs.existsSync(path.join(out, '.fatal-demo.txt'))).toBe(true);
    expect(readParts(out).map((r) => r.status)).toEqual(['failed']);
    expect(fs.existsSync(path.join(out, 'demo.webm'))).toBe(false);
  });

  test('a flaky scene is retried on a fresh context and records attempts 2', async () => {
    const out = tmpDir();
    const { browser, calls } = fakeBrowser();
    let n = 0;
    const clip = okClip({
      scenes: async (page, c) => {
        if (++n === 1) throw new Error('locator timeout');
        await c.ready();
        await caption(page, 'Second try', 1);
      },
    });
    await recordClip(browser, 'http://localhost:1', clip, env(out));
    expect(calls.contexts).toBe(2);
    expect(readParts(out)[0].attempts).toBe(2);
  });

  test('a scene that never calls ready(), has no captions, or misses a quote fails', async () => {
    const { browser } = fakeBrowser();
    await expect(recordClip(browser, 'http://x', okClip({ scenes: async () => {} }), env(tmpDir()))).rejects.toThrow(/ready/);
    await expect(recordClip(browser, 'http://x', okClip({ scenes: async (_p, c) => c.ready() }), env(tmpDir()))).rejects.toThrow(/no captions/);
    await expect(recordClip(browser, 'http://x', okClip({ quotes: ['Deny everything'] }), env(tmpDir()))).rejects.toThrow(/quote/);
  });

  test('a flag-gated page that redirected fails the landing assertion', async () => {
    const { browser } = fakeBrowser({ url: 'http://localhost/' });
    const clip = okClip({ landing: { path: '/backlog/board', landmark: '[data-testid="board"]' } });
    await expect(recordClip(browser, 'http://x', clip, env(tmpDir()))).rejects.toThrow(/expected final path \/backlog\/board/);
  });

  test('a clip longer than the budget cap fails without retry', async () => {
    const out = tmpDir();
    const { browser, calls } = fakeBrowser();
    await expect(recordClip(browser, 'http://x', okClip(), env(out, { clipMaxDurationMs: 1 }))).rejects.toThrow(/cap/);
    expect(calls.contexts).toBe(1);
  });
});

describe('ensureFlags', () => {
  test('reads the flag back and fails when a write was silently ignored', async () => {
    const ok = (async (url: string) => new Response(JSON.stringify(String(url).endsWith('GetFeatureFlags') ? { flags: [{ name: 'backlog', enabled: true }] } : {}))) as unknown as typeof fetch;
    await ensureFlags('http://x', ['backlog'], ok);
    const ignored = (async (url: string) => new Response(JSON.stringify(String(url).endsWith('GetFeatureFlags') ? { flags: [{ name: 'backlog', enabled: false }] } : {}))) as unknown as typeof fetch;
    await expect(ensureFlags('http://x', ['backlog'], ignored)).rejects.toThrow(/did not turn on/);
  });
});

describe('budgets', () => {
  test('the clip cap comes from tools/promo/budgets.json (60 s)', () => {
    expect(readClipMaxDurationMs()).toBe(60_000);
  });
});

const shot = (name: string, route: string) => ({ name, route, landmark: 'main', formFactor: 'mobile' as const, proves: async () => undefined });

describe('recordShotList', () => {
  const list = (extra: Partial<ShotListSpec> = {}): ShotListSpec => ({
    name: 'mobile',
    shots: [
      shot('a-mobile', '/'),
      shot('b-mobile', '/x'),
    ],
    ...extra,
  });

  test('records every shot as one manifest part with the form factor and attempts', async () => {
    const out = tmpDir();
    const { browser } = fakeBrowser({ url: 'http://localhost/x' });
    await recordShotList(browser, 'http://localhost:1', list({ shots: [shot('b-mobile', '/x')] }), env(out));
    const rows = readParts(out);
    expect(rows.map((r) => `${r.name}:${r.format}:${r.status}`)).toEqual(['b-mobile:png:recorded']);
    expect(rows[0]).toMatchObject({ attempts: 1, themeId: 'grimdark', formFactor: 'mobile', src: 'shots/b-mobile.png', width: 390, height: 844 });
    expect(fs.existsSync(path.join(out, 'shots', 'b-mobile.png'))).toBe(true);
  });

  test("dumps each shot's DOM text so a still is scanned by more than OCR", async () => {
    const out = tmpDir();
    const { browser } = fakeBrowser({ url: 'http://localhost/x', domText: 'Needs approval' });
    await recordShotList(browser, 'http://localhost:1', list({ shots: [shot('b-mobile', '/x')] }), env(out));
    expect(fs.readFileSync(path.join(out, 'dom-text', 'shot-b-mobile.txt'), 'utf8')).toBe('Needs approval');
  });

  test('a wrong theme fails once, leaves a fatal marker and one failed row per shot', async () => {
    const out = tmpDir();
    const { browser } = fakeBrowser({ background: 'rgb(15, 17, 23)' });
    await expect(recordShotList(browser, 'http://localhost:1', list(), env(out))).rejects.toThrow('expected theme class grimdark');
    expect(fs.existsSync(path.join(out, '.fatal-mobile.txt'))).toBe(true);
    expect(readParts(out).map((r) => `${r.name}:${r.status}`)).toEqual(['a-mobile:failed', 'b-mobile:failed']);
  });

  test('flags are enabled and read back first', async () => {
    const urls: string[] = [];
    const fetchFn = (async (u: string) => {
      urls.push(String(u));
      return new Response(JSON.stringify({ pathExists: true, flags: [{ name: 'backlog', enabled: true }] }));
    }) as unknown as typeof fetch;
    const { browser } = fakeBrowser({ url: 'http://localhost/' });
    await recordShotList(browser, 'http://localhost:1', list({ flags: ['backlog'], shots: [shot('a-mobile', '/')] }), env(tmpDir(), { fetchFn }));
    expect(urls.some((u) => u.endsWith('/UpdateFeatureFlag'))).toBe(true);
    expect(urls.some((u) => u.endsWith('/GetFeatureFlags'))).toBe(true);
  });
});

describe('demo server guard', () => {
  const unmarked = (urls: string[]) =>
    (async (u: string) => {
      urls.push(String(u));
      return new Response(JSON.stringify({ pathExists: false }));
    }) as unknown as typeof fetch;

  test('a server without the seeder marker gets no flag change, no browser and a fatal marker', async () => {
    for (const run of [
      (b: never, e: RecordEnv) => recordClip(b, 'http://localhost:1', okClip({ flags: ['backlog'] }), e),
      (b: never, e: RecordEnv) => recordShotList(b, 'http://localhost:1', { name: 'demo', flags: ['backlog'], shots: [shot('a', '/')] }, e),
    ]) {
      const out = tmpDir();
      const urls: string[] = [];
      const { browser, calls } = fakeBrowser();
      await expect(run(browser as never, env(out, { fetchFn: unmarked(urls) }))).rejects.toThrow(/no ~\/\.ssq-website-demo-server/);
      expect(urls).toEqual(['http://localhost:1/api/session.v1.SessionService/ListPathCompletions']);
      expect(calls.contexts).toBe(0);
      expect(fs.existsSync(path.join(out, '.fatal-demo.txt'))).toBe(true);
    }
  });

  test('the live service ports are refused without any request', async () => {
    for (const url of ['http://localhost:8543', 'https://box:8444']) {
      const urls: string[] = [];
      await expect(assertDemoServer(url, unmarked(urls))).rejects.toThrow(/live service/);
      expect(urls).toEqual([]);
    }
  });

  test('the marker name is the one the seeder creates', () => {
    const seeder = fs.readFileSync(path.resolve(__dirname, '../../../demo/scenario/rpc.go'), 'utf8');
    expect(seeder).toContain(`DemoMarker = "${DEMO_MARKER}"`);
  });
});

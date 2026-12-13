// @feature website-demos
// Still captures for tour steps: deterministic (reduced motion, no animations, fonts
// loaded), masked where the page prints a version or build stamp, desktop or mobile.
import type { Browser, BrowserContext, Page } from '@playwright/test';
import * as fs from 'fs';
import * as path from 'path';
import { SceneAssertionError, THEME_ID, assertGrimdark, assertLanding, dumpDomText } from './assertions';
import { type FormFactor, type MediaEntry, type Seeded, fileFacts } from './manifest';
import { assertSettled } from './proofs';
import type { ShotSpec } from './scene';

export const DESKTOP_VIEWPORT = { width: 1280, height: 720 } as const;
export const MOBILE_VIEWPORT = { width: 390, height: 844 } as const;

/** Pages print these; masking keeps a shot identical across builds. */
export const DEFAULT_MASKS: readonly string[] = ['[data-testid="build-provenance"]', '[data-testid="tymuxd-version"]'];

/** Grimdark gold on near-black; same pair the caption overlay uses. Contrast is unit-tested. */
export const BADGE_COLORS = { fill: '#c0a020', text: '#0c0a08' } as const;

export function viewportFor(formFactor: FormFactor = 'desktop') {
  return formFactor === 'mobile' ? MOBILE_VIEWPORT : DESKTOP_VIEWPORT;
}

/** The DOM-text dump name for a still; the prefix keeps it clear of a clip's dump, which the clip check matches by name. */
export function shotDomName(name: string): string {
  return `shot-${name}`;
}

export function shotSrc(name: string): string {
  return `shots/${name}.png`;
}

/** Device pixel ratio for shots; the viewport (and so the layout) is unchanged by it. */
export function shotScale(env: NodeJS.ProcessEnv = process.env): number {
  const n = Number(env.WEBSITE_DEMO_DPR ?? '1');
  return Number.isFinite(n) && n >= 1 && n <= 3 ? n : 1;
}

export interface ContextOptions {
  baseURL: string;
  formFactor?: FormFactor;
  video?: { dir: string };
}

/** A fresh context in the shot's form factor. Mobile is touch with a 390x844 viewport. */
export async function newShotContext(browser: Browser, opts: ContextOptions): Promise<BrowserContext> {
  const ff = opts.formFactor ?? 'desktop';
  const viewport = viewportFor(ff);
  return browser.newContext({
    baseURL: opts.baseURL,
    viewport,
    deviceScaleFactor: shotScale(),
    isMobile: ff === 'mobile',
    hasTouch: ff === 'mobile',
    reducedMotion: 'reduce',
    // Pages print the browser's time zone, which would publish where the capture ran.
    timezoneId: 'UTC',
    ...(opts.video ? { recordVideo: { dir: opts.video.dir, size: viewport } } : {}),
  });
}

async function fontsReady(page: Page): Promise<void> {
  const ok = await page.evaluate(async () => {
    await document.fonts.ready;
    const family = getComputedStyle(document.body).fontFamily.split(',')[0].trim();
    return document.fonts.check(`16px ${family}`);
  });
  if (!ok) throw new SceneAssertionError('body font did not finish loading before the shot');
}

export const BADGE_SIZE = 28;
const BADGE_GAP = 3;

export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface Size {
  width: number;
  height: number;
}

/** A small target must be wholly on screen; one larger than the viewport must start on it. */
export function inViewport(t: Box, vp: Size): boolean {
  const axis = (start: number, len: number, max: number) => len > 0 && start >= -2 && start < max && (len > max || start + len <= max + 2);
  return axis(t.left, t.width, vp.width) && axis(t.top, t.height, vp.height);
}

/**
 * Where a marker goes so it does not cover its target: left of it, else above, right or
 * below. A target with no room on any side gets it in its top-right corner.
 */
export function badgeAt(t: Box, vp: Size): { left: number; top: number } {
  const beside = t.top + (Math.min(t.height, BADGE_SIZE) - BADGE_SIZE) / 2;
  const sides = [
    { left: t.left - BADGE_SIZE - BADGE_GAP, top: beside },
    { left: t.left, top: t.top - BADGE_SIZE - BADGE_GAP },
    { left: t.left + t.width + BADGE_GAP, top: beside },
    { left: t.left, top: t.top + t.height + BADGE_GAP },
  ];
  const fits = (p: { left: number; top: number }) => p.left >= 0 && p.top >= 0 && p.left + BADGE_SIZE <= vp.width && p.top + BADGE_SIZE <= vp.height;
  return sides.find(fits) ?? { left: Math.min(t.left + t.width, vp.width) - BADGE_SIZE - BADGE_GAP, top: Math.max(0, t.top) + BADGE_GAP };
}

async function drawBadges(page: Page, spec: ShotSpec): Promise<void> {
  for (const { selector, n } of spec.annotations ?? []) {
    const target = page.locator(selector).first();
    const box = await target.evaluate((el) => {
      const r = el.getBoundingClientRect();
      return { left: r.left, top: r.top, width: r.width, height: r.height };
    }, undefined, { timeout: 10_000 }).catch(() => null);
    if (!box) throw new SceneAssertionError(`${spec.name}: annotation target not found: ${selector}`);
    const vp = viewportFor(spec.formFactor);
    if (!inViewport(box, vp)) throw new SceneAssertionError(`${spec.name}: marker ${n} target is off screen: ${selector} ${JSON.stringify(box)}`);
    await page.evaluate(
      ({ at, n: num, size, colors }) => {
        const badge = document.createElement('div');
        badge.setAttribute('data-demo-badge', String(num));
        badge.textContent = String(num);
        badge.style.cssText = `position:fixed;left:${at.left}px;top:${at.top}px;width:${size}px;height:${size}px;
          border-radius:50%;background:${colors.fill};color:${colors.text};font:700 16px/${size}px system-ui,sans-serif;
          text-align:center;box-shadow:0 0 0 2px ${colors.text};z-index:2147483646;pointer-events:none`;
        // A modal <dialog> sits in the top layer, above any z-index.
        (document.querySelector('dialog[open]') ?? document.body).appendChild(badge);
      },
      { at: badgeAt(box, vp), n, size: BADGE_SIZE, colors: BADGE_COLORS },
    );
  }
}

export interface ShotContext {
  outDir: string;
  commit: string;
  seeded?: Seeded;
}

/** Captures the page as it is now (navigation, landing check and Grimdark check belong to the caller). */
export async function captureShot(page: Page, spec: ShotSpec, ctx: ShotContext): Promise<MediaEntry> {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await fontsReady(page);
  await spec.prepare?.(page);
  await spec.proves(page);
  await assertSettled(page);
  await drawBadges(page, spec);
  const ff = spec.formFactor ?? 'desktop';
  const src = shotSrc(spec.name);
  const file = path.join(ctx.outDir, src);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  // A still has no other text to scan: dump it like a clip so the banned-term and leak scans read what the shot shows.
  await dumpDomText(page, ctx.outDir, shotDomName(spec.name));
  await page.screenshot({
    path: file,
    type: 'png',
    animations: 'disabled',
    caret: 'hide',
    mask: [...DEFAULT_MASKS, ...(spec.mask ?? [])].map((s) => page.locator(s)),
  });
  return { name: spec.name, format: 'png', status: 'recorded', src, ...fileFacts(file), commit: ctx.commit, themeId: THEME_ID, seeded: spec.seeded ?? ctx.seeded, formFactor: ff, ...pixelSize(ff) };
}

function pixelSize(ff: FormFactor): { width: number; height: number } {
  const { width, height } = viewportFor(ff);
  const scale = shotScale();
  return { width: width * scale, height: height * scale };
}

/** Opens the shot's route in its own context, asserts landing and theme, then captures. */
export async function recordShot(browser: Browser, spec: ShotSpec, ctx: ShotContext & { baseURL: string; init: (c: BrowserContext) => Promise<void> }): Promise<MediaEntry> {
  const context = await newShotContext(browser, { baseURL: ctx.baseURL, formFactor: spec.formFactor });
  try {
    await ctx.init(context);
    const page = await context.newPage();
    await page.goto(spec.route);
    await assertLanding(page, { path: spec.route.split('?')[0], landmark: spec.landmark });
    await assertGrimdark(page);
    return await captureShot(page, spec, ctx);
  } finally {
    await context.close();
    await spec.cleanup?.(ctx.baseURL);
  }
}

// @feature website-demos
// What a still must show before it is captured. Every ShotSpec has a `proves`; captureShot
// also refuses a page that is still loading, whatever the shot claims.
import { expect, type Locator, type Page } from '@playwright/test';
import { SceneAssertionError } from './assertions';

export const PROOF_TIMEOUT = 20_000;

export type Proof = (page: Page) => Promise<void>;

/** Every selector has a visible match. */
export function visible(...selectors: string[]): Proof {
  return async (page) => {
    for (const s of selectors) await expect(page.locator(s).first(), s).toBeVisible({ timeout: PROOF_TIMEOUT });
  };
}

/** The locator's first match is visible and inside the viewport, so the still contains it. */
export async function onScreen(target: Locator, what: string): Promise<void> {
  await expect(target.first(), what).toBeInViewport({ timeout: PROOF_TIMEOUT });
}

/** Every text (string or pattern) is on screen. */
export function seen(...texts: (string | RegExp)[]): Proof {
  return async (page) => {
    for (const t of texts) await onScreen(page.getByText(t).filter({ visible: true }), String(t));
  };
}

/** Like seen, but only inside the open dialog: the page behind it often repeats the text off screen. */
export function inDialog(...texts: (string | RegExp)[]): Proof {
  return async (page) => {
    for (const t of texts) await onScreen(page.getByRole('dialog').getByText(t).filter({ visible: true }), String(t));
  };
}

export async function atLeast(target: Locator, min: number, what: string): Promise<void> {
  await expect.poll(() => target.count(), { message: `${what}: fewer than ${min}`, timeout: PROOF_TIMEOUT }).toBeGreaterThanOrEqual(min);
}

export function all(...proofs: Proof[]): Proof {
  return async (page) => {
    for (const p of proofs) await p(page);
  };
}

/** Visible loading text or skeletons; runs in the page. */
function loadingMarkers(): string[] {
  const shown = (el: Element) => {
    const r = el.getBoundingClientRect();
    const s = getComputedStyle(el);
    return r.width > 0 && r.height > 0 && r.top < innerHeight && r.bottom > 0 && s.visibility !== 'hidden' && s.opacity !== '0';
  };
  const found: string[] = [];
  const text = /^\s*(Connecting(\.\.\.|…)|Initializing( terminal)?(\.\.\.|…)|(Loading|Starting)[\w ]{0,30}(\.\.\.|…))\s*$/;
  for (const el of Array.from(document.body.querySelectorAll('*'))) {
    const own = Array.from(el.childNodes).filter((n) => n.nodeType === 3).map((n) => n.textContent).join('');
    if (text.test(own) && shown(el)) found.push(own.trim());
  }
  for (const el of Array.from(document.querySelectorAll('[class*="skeleton" i], [data-testid*="skeleton" i]'))) {
    if (shown(el)) found.push('loading skeleton');
  }
  return found;
}

export async function assertSettled(page: Page, timeoutMs = PROOF_TIMEOUT): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const found = (await page.evaluate(loadingMarkers)) ?? [];
    if (found.length === 0) return;
    if (Date.now() > deadline) throw new SceneAssertionError(`page is still loading: ${[...new Set(found)].join(', ')}`);
    await new Promise((r) => setTimeout(r, 250));
  }
}

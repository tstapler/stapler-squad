import type { Page } from '@playwright/test';
import { devices } from '@playwright/test';

/**
 * The four viewport profiles every notification surface is verified at
 * (design/ux.md XA-1, XA-13). The playwright config's projects are all 1280x800,
 * so a spec opts in per `describe`: `test.use(profiles.V2.use)`.
 */
export interface ViewportProfile {
  name: string;
  /** Spread into `test.use()`. */
  use: {
    viewport: { width: number; height: number };
    isMobile: boolean;
    hasTouch: boolean;
    userAgent?: string;
    contextOptions?: { screen: { width: number; height: number } };
  };
}

const phone = devices['Pixel 7'];

export const V1_DESKTOP: ViewportProfile = {
  name: 'V1-desktop',
  use: { viewport: { width: 1280, height: 800 }, isMobile: false, hasTouch: false },
};

export const V2_PORTRAIT: ViewportProfile = {
  name: 'V2-portrait',
  use: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, userAgent: phone.userAgent },
};

export const V3_LANDSCAPE: ViewportProfile = {
  name: 'V3-landscape',
  use: { viewport: { width: 844, height: 390 }, isMobile: true, hasTouch: true, userAgent: phone.userAgent },
};

/** V2 with the soft keyboard open: apply with `setKeyboardOpen` after navigation. */
export const V4_PORTRAIT_KEYBOARD: ViewportProfile = {
  name: 'V4-portrait-keyboard',
  use: V2_PORTRAIT.use,
};

/**
 * The owner's Android phone (Chrome), measured from its client-log lines on 2026-12-19:
 * screen=444x961 inner=662x1119 vv=662x1119 dpr=1.632, keyboard open kb=413 (vv height 706).
 * The page lays out at 662 CSS px wide (the 600-899 "foldable" breakpoint), not the ~411 a Pixel reports.
 */
export const OWNER_ANDROID: ViewportProfile = {
  name: 'owner-android',
  // screen is 1.49x narrower than the layout viewport (Chrome page zoom ~67%), which is what sizes touch targets.
  use: { viewport: { width: 662, height: 1119 }, isMobile: true, hasTouch: true, userAgent: phone.userAgent, contextOptions: { screen: { width: 444, height: 961 } } },
};
export const OWNER_ANDROID_DPR = 1.632;
/** The owner's keyboard height in CSS px (logged kb=413). */
export const GBOARD_CSS_PX = 413;

export const profiles = {
  V1: V1_DESKTOP,
  V2: V2_PORTRAIT,
  V3: V3_LANDSCAPE,
  V4: V4_PORTRAIT_KEYBOARD,
} as const;

/**
 * Opens or closes the soft keyboard through the same signal ViewportProvider
 * consumes: the visual viewport's height shrinking. Playwright cannot raise a real
 * keyboard, so this overrides `window.visualViewport.height` and fires its resize
 * event; the real-keyboard leg is the operator's DV-3.
 */
export async function setKeyboardOpen(page: Page, heightPx: number): Promise<void> {
  await page.evaluate((keyboardPx) => {
    const vv = window.visualViewport;
    if (!vv) throw new Error('visualViewport is not available in this browser context');
    Object.defineProperty(vv, 'height', {
      configurable: true,
      get: () => window.innerHeight - keyboardPx,
    });
    vv.dispatchEvent(new Event('resize'));
  }, heightPx);
}

/**
 * Android Chrome's default soft-keyboard behaviour (interactive-widget=resizes-visual): the layout viewport
 * keeps its size and only the visual viewport shrinks, and Chrome scrolls the visual viewport to keep the
 * focused caret visible. This drives the real ViewportProvider path (vv.height, vv.offsetTop, scroll event).
 * Headless Chromium cannot raise a real IME, so this is a model; the owner device is the arbiter.
 */
export async function openAndroidKeyboard(page: Page, keyboardCssPx: number = GBOARD_CSS_PX, opts: { pageLeft?: number } = {}): Promise<void> {
  await page.evaluate(([kb, pageLeft]) => {
    const vv = window.visualViewport;
    if (!vv) throw new Error('visualViewport is not available in this browser context');
    const def = (k: string, v: number) => Object.defineProperty(vv, k, { configurable: true, get: () => v });
    def('height', window.innerHeight - kb);
    def('offsetTop', 0);
    def('pageLeft', pageLeft);
    def('offsetLeft', pageLeft);
    vv.dispatchEvent(new Event('resize'));
    vv.dispatchEvent(new Event('scroll'));
  }, [keyboardCssPx, opts.pageLeft ?? 0] as const);
}

export interface OverflowReport {
  innerWidth: number;
  scrollWidth: number;
  /** Visible elements whose right edge passes the layout viewport, outermost first. */
  clipped: string[];
}

/** Horizontal overflow of the page and of every visible element, with tag, testid and edges for a failure message. */
export async function measureHorizontalOverflow(page: Page): Promise<OverflowReport> {
  return page.evaluate(() => {
    const w = window.innerWidth;
    const clipped: string[] = [];
    for (const el of Array.from(document.body.querySelectorAll('*'))) {
      const cs = getComputedStyle(el);
      if (cs.visibility === 'hidden' || cs.display === 'none') continue;
      const r = el.getBoundingClientRect();
      if (!r.width || r.left >= w || r.right <= w + 1) continue;
      // A child of a horizontal scroller is meant to extend past the edge; only its scroller's own box counts.
      let scrolled = false;
      for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
        const o = getComputedStyle(p).overflowX;
        if ((o === 'auto' || o === 'scroll' || o === 'hidden') && p.getBoundingClientRect().right <= w + 1) { scrolled = true; break; }
      }
      if (scrolled) continue;
      const id = el.getAttribute('data-testid');
      clipped.push(`${el.tagName.toLowerCase()}${id ? `[${id}]` : ''} left=${Math.round(r.left)} right=${Math.round(r.right)}`);
    }
    return { innerWidth: w, scrollWidth: document.documentElement.scrollWidth, clipped: clipped.slice(0, 12) };
  });
}

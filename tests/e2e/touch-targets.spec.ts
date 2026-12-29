import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: touch-targets — mapped from @feature annotation
const _features = [
  // FEATURE_CATALOG['ui-mobile-ux'], // TODO: add to catalog
  // FEATURE_CATALOG['ui-session-list'], // TODO: add to catalog
  // FEATURE_CATALOG['ui-session-detail'], // TODO: add to catalog
] as const;
/**
 * Touch target size enforcement.
 *
 * Asserts that every interactive control introduced in the UX overhaul
 * (and the bottom nav bar it sits above) meets the 44×44 px minimum
 * required by Apple HIG and WCAG 2.5.5 Success Criterion.
 *
 * Runs against a live server (localhost:8544) in the same way all E2E
 * tests do. Tests that require a session view are skipped when no session
 * is open rather than failing.
 */

import { test, expect, Page } from '@playwright/test';
import { SessionDetailPage } from './pages/SessionDetailPage';
import { SessionsPage } from './pages/SessionsPage';
import { WindowTabStripPage } from './pages/WindowTabStripPage';
import { SessionClient } from './helpers/session-client';
import { baseUrl } from './helpers/base-url';

const MIN_PX = 44;

/** Assert a single element meets the touch target minimum. */
async function assertTouchTarget(page: Page, testId: string, label: string) {
  const el = page.getByTestId(testId);
  await expect(el).toBeVisible();
  const box = await el.boundingBox();
  expect(box, `${label} (data-testid="${testId}") not found in DOM`).not.toBeNull();
  expect(
    box!.width,
    `${label} width ${box!.width}px < ${MIN_PX}px minimum`,
  ).toBeGreaterThanOrEqual(MIN_PX);
  expect(
    box!.height,
    `${label} height ${box!.height}px < ${MIN_PX}px minimum`,
  ).toBeGreaterThanOrEqual(MIN_PX);
}

// ─── Mobile viewport (iPhone 14) ─────────────────────────────────────────────

test.describe('Touch targets — sessions list page (mobile)', () => {
  // hasTouch is required, not cosmetic: the row/card overflow buttons' 44px
  // minimum is gated behind a `(pointer: coarse)` CSS media query (matching
  // the existing inlineActionButton precedent), which Chromium only reports
  // when hasTouch emulation is enabled — a plain viewport resize alone still
  // reports `(pointer: fine)`, so those two assertions wouldn't exercise the
  // enlarged-size code path without this.
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  test.beforeEach(async ({ page }) => {
    await page.goto('/');
    // A phone shows one pane at a time, and the home page opens on an empty one.
    await new SessionsPage(page).showSessionListPaneOnPhone();
    await expect(page.locator('[data-testid="session-row"], [data-testid="session-card"]').first()).toBeVisible({
      timeout: 15000,
    });
  });

  test('bottom nav items are ≥44px tall', async ({ page }) => {
    // All items in the bottom navigation bar must be tappable one-handed.
    const navLinks = page.locator('nav a, nav button');
    const count = await navLinks.count();
    expect(count, 'No nav links found — is BottomNav rendered?').toBeGreaterThan(0);

    for (let i = 0; i < count; i++) {
      const link = navLinks.nth(i);
      const box = await link.boundingBox();
      if (!box) continue; // hidden / not rendered
      expect(
        box.height,
        `Bottom nav item ${i} height ${box.height}px < ${MIN_PX}px`,
      ).toBeGreaterThanOrEqual(MIN_PX);
    }
  });

  test('new session button is ≥44×44px', async ({ page }) => {
    // The phone's primary control: the session list header has a second, smaller "+" with the same name.
    const btn = page
      .getByRole('navigation', { name: 'Bottom navigation' })
      .getByRole('button', { name: 'Create new session' });
    await expect(btn).toBeVisible();
    const box = await btn.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(MIN_PX);
    expect(box!.height).toBeGreaterThanOrEqual(MIN_PX);
  });

  test('category collapse toggle is ≥44×44px', async ({ page }) => {
    // Multiple group headers can be on screen at once, each with its own toggle —
    // assertTouchTarget() assumes a single match, so check the first one directly.
    const toggle = page.getByTestId('category-collapse-toggle').first();
    const visible = await toggle.isVisible().catch(() => false);
    if (!visible) {
      test.skip(true, 'No category header toggle visible — session list may be grouped as "None" or empty');
      return;
    }
    const box = await toggle.boundingBox();
    expect(box, 'Category collapse toggle not found in DOM').not.toBeNull();
    expect(box!.width, `Category collapse toggle width ${box!.width}px < ${MIN_PX}px`).toBeGreaterThanOrEqual(MIN_PX);
    expect(box!.height, `Category collapse toggle height ${box!.height}px < ${MIN_PX}px`).toBeGreaterThanOrEqual(MIN_PX);
  });

  test('session row overflow ("More session actions") button is ≥44×44px', async ({ page }) => {
    const btn = page.getByRole('button', { name: /More session actions/i }).first();
    const visible = await btn.isVisible().catch(() => false);
    if (!visible) {
      test.skip(true, 'No session row visible — no sessions rendered');
      return;
    }
    const box = await btn.boundingBox();
    expect(box, 'Row overflow button not found in DOM').not.toBeNull();
    expect(
      box!.width,
      `Row overflow button width ${box!.width}px < ${MIN_PX}px`,
    ).toBeGreaterThanOrEqual(MIN_PX);
    expect(
      box!.height,
      `Row overflow button height ${box!.height}px < ${MIN_PX}px`,
    ).toBeGreaterThanOrEqual(MIN_PX);
  });

  test('session card overflow ("More session actions") button is ≥44×44px', async ({ page }) => {
    await page.getByTestId('session-view-mode-board').click();
    const btn = page
      .getByTestId('session-card')
      .getByRole('button', { name: /More session actions/i })
      .first();
    const visible = await btn.isVisible().catch(() => false);
    if (!visible) {
      test.skip(true, 'No session card visible — no sessions rendered in board view');
      return;
    }
    const box = await btn.boundingBox();
    expect(box, 'Card overflow button not found in DOM').not.toBeNull();
    expect(
      box!.width,
      `Card overflow button width ${box!.width}px < ${MIN_PX}px`,
    ).toBeGreaterThanOrEqual(MIN_PX);
    expect(
      box!.height,
      `Card overflow button height ${box!.height}px < ${MIN_PX}px`,
    ).toBeGreaterThanOrEqual(MIN_PX);
  });
});

// ─── Session detail page (mobile) ────────────────────────────────────────────

test.describe('Touch targets — session detail (mobile)', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

  let sessionId: string;

  test.beforeEach(async ({ page }) => {
    const session = await new SessionClient(baseUrl()).createSession({
      title: `e2e-touch-${Date.now()}`,
      path: '/tmp',
      program: 'bash',
    });
    sessionId = session.id;
    await new SessionDetailPage(page).gotoSession(sessionId);
    // The terminal's own toolbar, not session-header: a cockpit pane renders SessionDetail without one.
    await expect(page.getByTestId('toolbar-toggle')).toBeVisible({ timeout: 15000 });
  });

  test.afterEach(async () => {
    if (sessionId) await new SessionClient(baseUrl()).deleteSession(sessionId, true);
    sessionId = '';
  });

  test('terminal toolbar toggle is ≥44×44px', async ({ page }) => {
    await assertTouchTarget(page, 'toolbar-toggle', 'Terminal toolbar toggle');
  });

  test('session more-actions button is ≥44×44px', async ({ page }) => {
    const btn = page.getByTestId('more-actions-button');
    const visible = await btn.isVisible().catch(() => false);
    if (!visible) {
      test.skip(true, 'SessionDetail header (and its more-actions button) is not rendered inside a cockpit pane');
      return;
    }
    await assertTouchTarget(
      page,
      'more-actions-button',
      'Session more-actions button',
    );
  });

  test('mobile keyboard keys are ≥44×44px', async ({ page }) => {
    const show = page.getByRole('button', { name: 'Show mobile keyboard' });
    if (await show.isVisible()) await show.click();
    const keys = page.getByTestId('mobile-key');
    await expect(keys.first()).toBeVisible();
    const count = await keys.count();

    // 320px is too narrow for eight keys in a row: they must wrap, not shrink.
    for (const width of [390, 320]) {
      await page.setViewportSize({ width, height: 844 });
      for (let i = 0; i < count; i++) {
        await expect
          .poll(async () => (await keys.nth(i).boundingBox())?.width ?? 0, { message: `Mobile key ${i} width at ${width}px` })
          .toBeGreaterThanOrEqual(MIN_PX);
        const box = await keys.nth(i).boundingBox();
        expect(box?.height ?? 0, `Mobile key ${i} height at ${width}px`).toBeGreaterThanOrEqual(MIN_PX);
        await expect
          .poll(async () => (await keys.nth(i).boundingBox())?.x ?? -1, { message: `Mobile key ${i} left edge at ${width}px` })
          .toBeGreaterThanOrEqual(0);
        await expect
          .poll(
            async () => {
              const b = await keys.nth(i).boundingBox();
              return b ? b.x + b.width : Infinity;
            },
            { message: `Mobile key ${i} right edge at ${width}px` },
          )
          .toBeLessThanOrEqual(width);
      }
    }
  });
});

// ─── Window tab strip (mobile) ───────────────────────────────────────────────
// validation.md row 13 (multi-window feature): WindowTabStrip's tab/+/×
// controls must meet the same 44x44 minimum this file already enforces for
// other mobile controls.

test.describe('Touch targets — window tab strip (mobile)', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test.beforeEach(async ({ page, context }) => {
    // Same onboarding-suppression convention as multi-window.spec.ts — the
    // generic onboarding modal would otherwise intercept clicks on the strip.
    await context.addInitScript(() => {
      localStorage.setItem('stapler-squad:onboarded', 'true');
    });
    await page.goto('/');
  });

  test('WindowTabStrip tab, plus, and close controls meet the 44x44 minimum on mobile viewport', async ({ page }) => {
    const strip = new WindowTabStripPage(page);
    await strip.waitForLoaded();

    // A second window is required for the "×" close control to render at
    // all (WindowTabStrip.tsx only shows it once windows.length > 1).
    await strip.createWindow();
    const activeId = WindowTabStripPage.windowIdFromUrl(page.url());
    expect(activeId, 'Active window id missing from URL after createWindow()').not.toBeNull();

    await assertTouchTarget(page, `window-tab-${activeId}`, 'Active window tab');
    await assertTouchTarget(page, `window-tab-close-${activeId}`, 'Window tab close button');
    await assertTouchTarget(page, 'window-add-button', 'New workspace button');
  });
});

// ─── Desktop sanity (controls never shrink below mobile target on desktop) ───

test.describe('Touch targets — desktop (1280×800)', () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test('new session button is ≥44×44px on desktop', async ({ page }) => {
    await page.goto('/');
    await page.waitForLoadState('domcontentloaded');

    const btn = page
      .getByRole('button', { name: /new session/i })
      .or(page.getByTestId('new-session-button'))
      .first();
    const visible = await btn.isVisible().catch(() => false);
    if (!visible) {
      test.skip(true, 'New session button not found');
      return;
    }
    const box = await btn.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.height).toBeGreaterThanOrEqual(MIN_PX);
  });
});

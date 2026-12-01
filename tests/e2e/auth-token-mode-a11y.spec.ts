// @feature auth:token-mode, auth:sign-in-steps, auth:header-indicator, auth:more-sheet-row
/**
 * Viewport, axe, layout-shift and computed-style criteria for the token-mode surfaces (validation
 * amendment to plan Story 1.4.2): UX-02, 10, 24, 31, 33, 35, 51, 56, 64, 65, 66, 68. Shares the
 * opt-in require_local_auth server helper with auth-token-mode.spec.ts, one server per file.
 */
import { test, expect, type Page } from '@playwright/test';
import type { TestServer } from './helpers/test-server';
import { assertReflow, axeAaViolations } from './helpers/a11y';
import { dismissTours, signInThroughLink, startTokenModeServer } from './helpers/local-sign-in';

const SERVER_BOOT_TIMEOUT_MS = 240_000;
const TEST_TIMEOUT_MS = 120_000;
const MIN_TEXT_CONTRAST = 4.5;
const PHONE_TARGET_PX = 44;
const CHIP_HEIGHT_PX = 32;
const MAX_CLS = 0.01;

/** Effective text/background contrast of the first element matching `selector`, compositing translucent backgrounds. */
async function textContrast(page: Page, selector: string): Promise<{ ratio: number; opacity: number }> {
  return page.locator(selector).first().evaluate((el) => {
    const parse = (c: string): [number, number, number, number] => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return [0, 0, 0, 1];
      const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0], p[1], p[2], p[3] ?? 1];
    };
    const lum = ([r, g, b]: number[]) => {
      const f = (v: number) => { const s = v / 255; return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4; };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    let bg: number[] = [255, 255, 255];
    const stack: [number, number, number, number][] = [];
    for (let n: Element | null = el; n; n = n.parentElement) {
      const c = parse(getComputedStyle(n).backgroundColor);
      if (c[3] > 0) stack.push(c);
      if (c[3] >= 1) break;
    }
    for (const [r, g, b, a] of stack.reverse()) bg = [r * a + bg[0] * (1 - a), g * a + bg[1] * (1 - a), b * a + bg[2] * (1 - a)];
    const fg = parse(getComputedStyle(el).color);
    const fgOver = [fg[0] * fg[3] + bg[0] * (1 - fg[3]), fg[1] * fg[3] + bg[1] * (1 - fg[3]), fg[2] * fg[3] + bg[2] * (1 - fg[3])];
    const [hi, lo] = [lum(fgOver), lum(bg)].sort((a, b) => b - a);
    return { ratio: (hi + 0.05) / (lo + 0.05), opacity: Number(getComputedStyle(el).opacity) };
  });
}

async function setTheme(page: Page, theme: 'light' | 'dark'): Promise<void> {
  await page.addInitScript((t) => localStorage.setItem('stapler-theme', t), theme);
}

test.describe('token mode a11y and layout', () => {
  test.describe.configure({ mode: 'serial', timeout: TEST_TIMEOUT_MS });

  let server: TestServer;
  const loginUrl = () => `${server.getBaseUrl()}/login`;

  test.beforeAll(async () => {
    test.setTimeout(SERVER_BOOT_TIMEOUT_MS);
    server = await startTokenModeServer('token-mode-a11y');
  });

  test.afterAll(async () => {
    await server?.stop();
  });

  test.beforeEach(async ({ context }) => {
    await dismissTours(context);
  });

  test('ux02_should_BeFocusableWrapAt320AndContainNoSecret_When_Rendered', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await page.goto(loginUrl());
    const command = page.getByTestId('signin-command');
    await expect(command).toBeVisible();
    await expect(command).toHaveAttribute('tabindex', '0');
    expect(await assertReflow(page)).toEqual([]);
    expect(await command.textContent()).not.toMatch(/Bearer|[0-9a-f]{32,}/i);
  });

  test('ux10_should_ShowPhoneLineAndMin44Buttons_When_Viewport375', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(loginUrl());
    await expect(page.getByTestId('phone-hint')).toContainText('On a phone?');
    for (const name of ['Copy command', 'Check again', 'Open link']) {
      const box = await page.getByRole('button', { name }).boundingBox();
      expect(box?.height, `${name} height`).toBeGreaterThanOrEqual(PHONE_TARGET_PX);
    }
  });

  test('ux24_should_ReserveChipSlotAndNotShift_When_SigningInAndLoading', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.addInitScript(() => {
      (window as unknown as { __cls: number }).__cls = 0;
      new PerformanceObserver((list) => {
        for (const entry of list.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) {
          if (!entry.hadRecentInput) (window as unknown as { __cls: number }).__cls += entry.value;
        }
      }).observe({ type: 'layout-shift', buffered: true });
    });
    await signInThroughLink(page, server);
    await expect(page.getByRole('button', { name: /^Signed in with sign-in link/ })).toBeVisible();
    const cls = await page.evaluate(() => (window as unknown as { __cls: number }).__cls);
    expect(cls).toBeLessThan(MAX_CLS);
  });

  test('ux31_should_ShowChipAbove768AndAlwaysHaveAccountEntry_When_ResizedAcrossWidths', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
    await expect(chip).toBeVisible();
    for (const [width, chipVisible] of [[768, false], [769, true], [899, true], [900, true]] as const) {
      await page.setViewportSize({ width, height: 800 });
      if (chipVisible) {
        await expect(chip, `chip at ${width}`).toBeVisible();
        await chip.click();
        await expect(page.getByRole('link', { name: 'Account' }), `Account at ${width}`).toBeVisible();
        await chip.click();
      } else {
        await expect(chip, `chip at ${width}`).toBeHidden();
        await page.getByRole('button', { name: 'More navigation options' }).click();
        await expect(page.getByRole('link', { name: 'Account' }), `Account at ${width}`).toBeVisible();
        await page.keyboard.press('Escape');
      }
    }
  });

  test('ux33_ux65_should_ShowFocusRingAndTargetSizes_When_TabbedOntoChipAndMenu', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
    await expect(chip).toBeVisible();
    await chip.focus();
    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Tab');
    await expect(chip).toBeFocused();
    const ring = await chip.evaluate((el) => {
      const s = getComputedStyle(el);
      return { style: s.outlineStyle, width: parseFloat(s.outlineWidth), height: el.getBoundingClientRect().height };
    });
    expect(ring.style).not.toBe('none');
    expect(ring.width).toBeGreaterThanOrEqual(2);
    expect(ring.height).toBeGreaterThanOrEqual(CHIP_HEIGHT_PX);

    await chip.click();
    const signOut = page.getByRole('group', { name: 'Session' }).getByRole('button', { name: 'Sign out' });
    await signOut.focus();
    const target = await signOut.evaluate((el) => {
      const s = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      return { outline: s.outlineStyle, w: r.width, h: r.height };
    });
    expect(target.outline).not.toBe('none');
    expect(target.h).toBeGreaterThanOrEqual(24);
    expect(target.w).toBeGreaterThanOrEqual(24);
  });

  test('ux35_should_Have44pxTargetAndCloseOnEscape_When_MoreSheetOpenOnPhone', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await signInThroughLink(page, server);
    const more = page.getByRole('button', { name: 'More navigation options' });
    await more.click();
    const signOut = page.getByTestId('more-signout');
    await expect(signOut).toBeVisible();
    expect((await signOut.boundingBox())?.height).toBeGreaterThanOrEqual(PHONE_TARGET_PX);
    await page.keyboard.press('Escape');
    await expect(signOut).not.toBeInViewport();
    await more.click();
    await signOut.click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
  });

  test('ux56_should_ReachSignOutInTwoActions_When_DesktopAndPhone', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    await page.getByRole('button', { name: /^Signed in with sign-in link/ }).click();
    await page.getByRole('group', { name: 'Session' }).getByRole('button', { name: 'Sign out' }).click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);

    await page.setViewportSize({ width: 375, height: 800 });
    await signInThroughLink(page, server);
    await page.getByRole('button', { name: 'More navigation options' }).click();
    await page.getByTestId('more-signout').click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
  });

  for (const theme of ['light', 'dark'] as const) {
    test(`ux64_should_ReportZeroAxeViolations_When_LoginAndChipMenuIn_${theme}`, async ({ page }) => {
      await setTheme(page, theme);
      await page.setViewportSize({ width: 1280, height: 800 });
      await page.goto(loginUrl());
      await expect(page.getByTestId('signin-command')).toBeVisible();
      expect(await axeAaViolations(page, 'main')).toEqual([]);

      await signInThroughLink(page, server);
      const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
      await chip.click();
      await expect(page.getByRole('group', { name: 'Session' })).toBeVisible();
      expect(await axeAaViolations(page, '#auth-menu')).toEqual([]);
      await page.getByRole('group', { name: 'Session' }).getByRole('button', { name: 'Sign out' }).click();
      await expect(page).toHaveURL(/\/login/);
    });
  }

  test('ux66_should_KeepFullContrastText_When_CheckingAndSigningOut', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.route('**/auth/status', async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 1500));
      await route.continue();
    });
    await page.goto(loginUrl());
    const check = page.getByRole('button', { name: /Check again|Checking/ });
    await expect(check).toBeVisible();
    await check.click();
    await expect(page.getByRole('button', { name: 'Checking...' })).toHaveAttribute('aria-busy', 'true');
    const busy = await textContrast(page, 'button[aria-busy="true"]');
    expect(busy.opacity).toBe(1);
    expect(busy.ratio).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    const status = await textContrast(page, '[data-testid="phone-hint"]');
    expect(status.opacity).toBe(1);
    expect(status.ratio).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
  });

  test('ux68_should_NotAnimatePositionOrSize_When_PrefersReducedMotionReduce', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
    await chip.click();
    const motion = await page.evaluate(() => {
      const nodes = [...document.querySelectorAll<HTMLElement>('#auth-menu, #auth-menu *, [aria-controls="auth-menu"]')];
      return nodes
        .map((n) => ({ tag: n.tagName, transition: getComputedStyle(n).transitionDuration, animation: getComputedStyle(n).animationName }))
        .filter((m) => m.animation !== 'none' || m.transition.split(',').some((d) => parseFloat(d) > 0));
    });
    expect(motion).toEqual([]);
  });
});

// @feature auth:sign-in-steps, auth:header-indicator, auth:more-sheet-row
/**
 * Viewport, axe, layout-shift and computed-style criteria for the token-mode surfaces (validation
 * amendment to plan Story 1.4.2): UX-02, 10, 24, 31, 33, 35, 51, 56, 64, 65, 66, 68. The chip lives in the
 * DrawerNav footer (above 768px); the specs also guard that it does not cover pane header actions. Shares the
 * opt-in require_local_auth server helper with auth-token-mode.spec.ts, one server per file.
 */
import { test, expect, type Page } from '@playwright/test';
import type { TestServer } from './helpers/test-server';
import { assertReflow, axeAaViolations } from './helpers/a11y';
import { dismissTours, signInThroughLink, startTokenModeServer } from './helpers/local-sign-in';

const SERVER_BOOT_TIMEOUT_MS = 240_000;
const TEST_TIMEOUT_MS = 120_000;
const FIRST_PAINT_TIMEOUT_MS = 15_000;
const MIN_NON_TEXT_CONTRAST = 3;
const MIN_TEXT_CONTRAST = 4.5;
const PHONE_TARGET_PX = 44;
const CHIP_HEIGHT_PX = 32;
const MAX_CLS = 0.01;
/** The global reduced-motion reset clamps durations to 0.00001s rather than 0. */
const MOTION_EPSILON_S = 0.001;

/** Effective foreground (`color` or `outlineColor`) over background contrast of the first element matching `selector` (background taken from the element or its parent), compositing translucent backgrounds. */
async function textContrast(
  page: Page,
  selector: string,
  colorProp: 'color' | 'outlineColor' = 'color',
  against: 'self' | 'parent' = 'self',
): Promise<{ ratio: number; opacity: number }> {
  return page.locator(selector).first().evaluate((el, [prop, from]) => {
    const parse = (c: string): [number, number, number, number] => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) throw new Error(`unparseable color "${c}" (expected rgb()/rgba())`);
      const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0], p[1], p[2], p[3] ?? 1];
    };
    const lum = ([r, g, b]: number[]) => {
      const f = (v: number) => { const s = v / 255; return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4; };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    let bg: number[] = [255, 255, 255];
    const stack: [number, number, number, number][] = [];
    for (let n: Element | null = from === 'parent' ? el.parentElement : el; n; n = n.parentElement) {
      const c = parse(getComputedStyle(n).backgroundColor);
      if (c[3] > 0) stack.push(c);
      if (c[3] >= 1) break;
    }
    for (const [r, g, b, a] of stack.reverse()) bg = [r * a + bg[0] * (1 - a), g * a + bg[1] * (1 - a), b * a + bg[2] * (1 - a)];
    const fg = parse(getComputedStyle(el)[prop]);
    const fgOver = [fg[0] * fg[3] + bg[0] * (1 - fg[3]), fg[1] * fg[3] + bg[1] * (1 - fg[3]), fg[2] * fg[3] + bg[2] * (1 - fg[3])];
    const [hi, lo] = [lum(fgOver), lum(bg)].sort((a, b) => b - a);
    return { ratio: (hi + 0.05) / (lo + 0.05), opacity: Number(getComputedStyle(el).opacity) };
  }, [colorProp, against] as const);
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
    await expect(command).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await expect(command).toHaveAttribute('tabindex', '0');
    expect(await assertReflow(page)).toEqual([]);
    expect(await command.textContent()).not.toMatch(/Bearer|[0-9a-f]{32,}/i);
  });

  test('ux10_should_ShowPhoneLineAndMin44Buttons_When_Viewport375', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(loginUrl());
    await expect(page.getByTestId('phone-hint')).toContainText('On a phone?', { timeout: FIRST_PAINT_TIMEOUT_MS });
    for (const name of ['Copy command', 'Check again', 'Open link']) {
      const box = await page.getByRole('button', { name }).boundingBox();
      expect(box?.height, `${name} height`).toBeGreaterThanOrEqual(PHONE_TARGET_PX);
    }
  });

  test('ux24_should_NotShiftLayout_When_SigningInAndLoading', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.addInitScript(() => {
      (window as unknown as { __cls: number }).__cls = 0;
      new PerformanceObserver((list) => {
        for (const entry of list.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) {
          if (!entry.hadRecentInput) (window as unknown as { __cls: number }).__cls += entry.value;
        }
      }).observe({ type: 'layout-shift', buffered: true });
    });
    await signInThroughLink(page, server);
    await expect(page.getByRole('button', { name: 'More navigation options' })).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await page.getByRole('button', { name: 'More navigation options' }).click();
    await expect(page.getByTestId('more-auth-row')).toBeVisible();
    const cls = await page.evaluate(() => (window as unknown as { __cls: number }).__cls);
    expect(cls).toBeLessThan(MAX_CLS);
  });

  test('ux31_should_ShowChipInDrawerAbove768AndAlwaysHaveAccountEntry_When_ResizedAcrossWidths', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByTestId('drawer-nav').getByRole('button', { name: /^Signed in with sign-in link/ });
    await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    for (const [width, chipVisible] of [[768, false], [769, true], [899, true], [900, true], [1280, true]] as const) {
      await page.setViewportSize({ width, height: 800 });
      if (chipVisible) {
        await expect(chip, `chip at ${width}`).toBeVisible();
        await chip.click();
        // The bottom-nav More sheet also holds an Account link below 900px, so scope to the chip menu.
        const menu = page.getByRole('group', { name: 'Session', exact: true });
        await expect(menu.getByRole('link', { name: 'Account' }), `Account at ${width}`).toBeVisible();
        await chip.click();
      } else {
        await expect(chip, `chip at ${width}`).toBeHidden();
        const more = page.getByRole('button', { name: 'More navigation options' });
        await more.click();
        await expect(page.getByRole('link', { name: 'Account' }), `Account at ${width}`).toBeVisible();
        await page.keyboard.press('Escape');
        await expect(more, `More sheet closed at ${width}`).toHaveAttribute('aria-expanded', 'false');
      }
    }
  });

  test('ux33_should_ShowFocusRingAndHeight32_When_TabbedOntoChip', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
    await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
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
  });

  for (const theme of ['light', 'dark'] as const) {
    test(`ux33_should_HaveFocusRingContrast3to1AgainstSurroundingSurface_When_TabbedOntoChipIn_${theme}`, async ({ page }) => {
      await setTheme(page, theme);
      await page.setViewportSize({ width: 1280, height: 800 });
      await signInThroughLink(page, server);
      const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
      await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
      await chip.focus();
      await page.keyboard.press('Shift+Tab');
      await page.keyboard.press('Tab');
      await expect(chip).toBeFocused();
      // The outline paints outside the chip, so measure it against the surface around the chip (the drawer footer).
      const ring = await textContrast(page, '[data-testid="auth-chip-slot"] button', 'outlineColor', 'parent');
      expect(ring.ratio, `${theme} focus ring contrast`).toBeGreaterThanOrEqual(MIN_NON_TEXT_CONTRAST);
    });

    test(`ux64_should_ReportZeroAxeViolations_When_ChipAndOpenMenuAt1280In_${theme}`, async ({ page }) => {
      await setTheme(page, theme);
      await page.setViewportSize({ width: 1280, height: 800 });
      await signInThroughLink(page, server);
      const chip = page.getByRole('button', { name: /^Signed in with sign-in link/ });
      await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
      expect(await axeAaViolations(page, '[data-testid="auth-chip-slot"]')).toEqual([]);
      await chip.click();
      await expect(page.getByRole('group', { name: 'Session', exact: true })).toBeVisible();
      expect(await axeAaViolations(page, '[data-testid="auth-chip-slot"]')).toEqual([]);
    });
  }

  test('ux31_should_KeepPaneHeaderActionsClickable_When_ChipShownAt1280', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    await expect(page.getByRole('button', { name: /^Signed in with sign-in link/ })).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    const header = page.locator('[data-testid^="pane-header-"]').first();
    await expect(header).toBeVisible();
    const { checked, covered } = await header.evaluate((root) => {
      const hits: string[] = [];
      let checked = 0;
      for (const button of root.querySelectorAll<HTMLElement>('button')) {
        const r = button.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) continue;
        checked += 1;
        const inset = 2;
        const points: [number, number][] = [
          [r.left + r.width / 2, r.top + r.height / 2],
          [r.left + inset, r.top + inset],
          [r.right - inset, r.top + inset],
          [r.left + inset, r.bottom - inset],
          [r.right - inset, r.bottom - inset],
        ];
        for (const [x, y] of points) {
          const top = document.elementFromPoint(x, y);
          if (!top || !button.contains(top)) hits.push(`${button.getAttribute('aria-label') ?? button.textContent} at (${Math.round(x)},${Math.round(y)}): covered by ${top?.tagName}`);
        }
      }
      return { checked, covered: hits };
    });
    expect(checked, 'pane header buttons checked').toBeGreaterThan(0);
    expect(covered).toEqual([]);
  });

  for (const [label, width, height] of [['1280x800', 1280, 800], ['1024x400', 1024, 400]] as const) {
    for (const drawer of ['expanded', 'collapsed'] as const) {
      test(`ux33_should_KeepAccountMenuInsideViewportAndUncovered_When_Drawer${drawer}At${label}`, async ({ page }) => {
        await page.setViewportSize({ width, height });
        await signInThroughLink(page, server);
        const toggle = page.getByRole('button', { name: 'Toggle navigation' });
        await expect(toggle).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
        if ((await toggle.getAttribute('aria-expanded')) !== String(drawer === 'expanded')) await toggle.click();
        await expect(toggle).toHaveAttribute('aria-expanded', String(drawer === 'expanded'));
        const chip = page.getByTestId('auth-chip-slot').getByRole('button', { name: /^Signed in with sign-in link/ });
        await expect(chip).toBeVisible();
        await chip.click();
        const menu = page.getByRole('group', { name: 'Session', exact: true });
        const signOut = menu.getByRole('button', { name: 'Sign out' });
        await expect(signOut).toBeVisible();

        const inViewportAndUncovered = async (when: string) => {
          // Let the drawer width transition and any repositioning settle.
          await page.evaluate(() =>
            Promise.all(
              document
                .getAnimations()
                .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
                .map((a) => a.finished.catch(() => undefined)),
            ),
          );
          // Retry: the panel is clamped by a ResizeObserver, so one read right after a resize can be stale.
          await expect
            .poll(
              async () => {
                const box = await menu.boundingBox();
                const vp = page.viewportSize()!;
                if (!box) return ['no box'];
                const problems: string[] = [];
                if (box.x < 0) problems.push(`left ${box.x}`);
                if (box.y < 0) problems.push(`top ${box.y}`);
                if (box.x + box.width > vp.width) problems.push(`right ${box.x + box.width} > ${vp.width}`);
                if (box.y + box.height > vp.height) problems.push(`bottom ${box.y + box.height} > ${vp.height}`);
                return problems;
              },
              { message: `${when} menu inside viewport` },
            )
            .toEqual([]);
          await signOut.scrollIntoViewIfNeeded();
          await expect
            .poll(
              () =>
                signOut.evaluate((el) => {
                  const r = el.getBoundingClientRect();
                  const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
                  return !!top && el.contains(top);
                }),
              { message: `${when} Sign out reachable (not covered)` },
            )
            .toBe(true);
        };

        await inViewportAndUncovered('open');
        await page.setViewportSize({ width: width - 120, height: Math.max(height - 60, 360) });
        await inViewportAndUncovered('after resize');
        await expect(menu).toBeVisible();
      });
    }
  }

  test('ux33_should_PlaceChipAfterDrawerLinksAndBeforeMainContent_When_TabbingAt1280', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await signInThroughLink(page, server);
    const chip = page.getByTestId('drawer-nav').getByRole('button', { name: /^Signed in with sign-in link/ });
    await expect(chip).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    const where = () =>
      page.evaluate(() => {
        const el = document.activeElement as HTMLElement | null;
        return { inDrawer: !!el?.closest('[data-testid="drawer-nav"]'), tag: el?.tagName, label: el?.getAttribute('aria-label') ?? '' };
      });
    await chip.focus();
    await page.keyboard.press('Shift+Tab');
    const before = await where();
    expect(before.inDrawer, 'previous tab stop is in the drawer').toBe(true);
    expect(before.tag, 'previous tab stop is a nav link').toBe('A');
    await page.keyboard.press('Tab');
    await expect(chip).toBeFocused();
    await page.keyboard.press('Tab');
    expect((await where()).label).toBe('Toggle navigation');
    await page.keyboard.press('Tab');
    expect((await where()).inDrawer, 'next tab stop after the drawer is main content').toBe(false);
  });

  test('ux65_should_DefineFocusVisibleAndMinTargets_When_LoginControlsTabbed', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(loginUrl());
    await expect(page.getByTestId('signin-command')).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    for (const name of ['Copy command', 'Open link', 'Check again']) {
      const control = page.getByRole('button', { name });
      await control.focus();
      await page.keyboard.press('Shift+Tab');
      await page.keyboard.press('Tab');
      await expect(control, `${name} focused`).toBeFocused();
      const measured = await control.evaluate((el) => {
        const s = getComputedStyle(el);
        const r = el.getBoundingClientRect();
        return { outline: s.outlineStyle, width: parseFloat(s.outlineWidth), w: r.width, h: r.height };
      });
      expect(measured.outline, `${name} outline`).not.toBe('none');
      expect(measured.width, `${name} outline width`).toBeGreaterThanOrEqual(2);
      expect(measured.w).toBeGreaterThanOrEqual(24);
      expect(measured.h).toBeGreaterThanOrEqual(24);
    }
  });

  test('ux35_should_Have44pxTargetAndCloseOnEscape_When_MoreSheetOpenOnPhone', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await signInThroughLink(page, server);
    const more = page.getByRole('button', { name: 'More navigation options' });
    await expect(more).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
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

  test('ux56_should_ReachSignOutInTwoTaps_When_PhoneViewport', async ({ page }) => {
    // Desktop half is tokenMode_should_ShowChipAndSignOut_When_DesktopSignedInByLink in auth-token-mode.spec.ts.
    await page.setViewportSize({ width: 375, height: 800 });
    await signInThroughLink(page, server);
    const more = page.getByRole('button', { name: 'More navigation options' });
    await expect(more).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await more.click();
    await page.getByTestId('more-signout').click();
    await expect(page).toHaveURL(/\/login\?reason=signed_out/);
  });

  for (const theme of ['light', 'dark'] as const) {
    test(`ux64_should_ReportZeroAxeViolations_When_LoginAndMoreSheetRowIn_${theme}`, async ({ page }) => {
      await setTheme(page, theme);
      await page.setViewportSize({ width: 1280, height: 800 });
      await page.goto(loginUrl());
      await expect(page.getByTestId('signin-command')).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
      expect(await axeAaViolations(page, 'main')).toEqual([]);

      await page.setViewportSize({ width: 375, height: 800 });
      await signInThroughLink(page, server);
      await page.getByRole('button', { name: 'More navigation options' }).click();
      await expect(page.getByTestId('more-auth-row')).toBeVisible();
      expect(await axeAaViolations(page, '[data-testid="more-auth-row"]')).toEqual([]);
      await page.getByTestId('more-signout').click();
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
    await expect(check).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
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
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(loginUrl());
    await expect(page.getByTestId('signin-command')).toBeVisible({ timeout: FIRST_PAINT_TIMEOUT_MS });
    await signInThroughLink(page, server);
    await page.getByRole('button', { name: 'More navigation options' }).click();
    await expect(page.getByTestId('more-auth-row')).toBeVisible();
    await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => undefined))));
    const motion = await page.evaluate((MOTION_EPSILON_S) => {
      const nodes = [...document.querySelectorAll<HTMLElement>('[data-testid="more-auth-row"], [data-testid="more-auth-row"] *, [data-testid="more-signout"]')];
      // UX-68 forbids animating position or size; a short colour change (hover background) is allowed.
      const geometry = /\b(all|transform|width|height|top|left|right|bottom|margin|padding|translate|scale)\b/;
      return nodes
        .map((n) => {
          const cs = getComputedStyle(n);
          const durations = cs.transitionDuration.split(',').map((d) => parseFloat(d));
          const props = cs.transitionProperty.split(',').map((x) => x.trim());
          const moving = props.filter((_, i) => (durations[i % durations.length] ?? 0) > MOTION_EPSILON_S && geometry.test(props[i]));
          return { tag: n.tagName, moving, animation: cs.animationName };
        })
        .filter((m) => m.animation !== 'none' || m.moving.length > 0);
    }, MOTION_EPSILON_S);
    expect(motion).toEqual([]);
  });
});

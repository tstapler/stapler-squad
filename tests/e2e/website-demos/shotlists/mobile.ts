// @feature website-demos
// The phone-layout set (390x844, touch). Each shot is the `tour.phoneFigure` of exactly one
// tour (website/tests/unit/mobile-shots.test.ts keeps the two in step). `backlog` is off by
// default, so the recorder turns it on and reads it back first; `flagsEnabled` mirrors that.
import { expect, type Page } from '@playwright/test';
import { PANE_SWITCHER, ROW, showPane, showSessionList, terminalConnected } from '../dashboard';
import { seen, visible } from '../proofs';
import type { ShotListSpec, ShotSpec } from '../scene';

export const flagsEnabled: string[] = ['backlog'];

const mobile = (spec: Omit<ShotSpec, 'formFactor'>): ShotSpec => ({ ...spec, formFactor: 'mobile' });

export const MOBILE_SHOTS: readonly ShotSpec[] = [
  mobile({ name: 'dashboard-mobile', route: '/', landmark: PANE_SWITCHER, prepare: showSessionList, proves: visible(ROW) }),
  mobile({ name: 'review-queue-mobile', route: '/review-queue', landmark: '[data-testid="review-queue"]', proves: seen('Approval Pending') }),
  mobile({
    // Tapping a row opens the session in its own pane; that pane's toolbar is the mobile terminal chrome.
    name: 'terminal-mobile',
    route: '/',
    landmark: PANE_SWITCHER,
    prepare: async (page: Page) => {
      await showSessionList(page);
      await page.locator(ROW).filter({ hasText: 'refactor-session-store' }).first().tap();
      await showPane(page, 'refactor-session-store');
      await page.locator('[data-testid="toolbar-toggle"]').waitFor();
      await terminalConnected(page);
    },
    proves: visible('[data-testid="toolbar-toggle"]'),
  }),
  mobile({
    name: 'backlog-mobile',
    route: '/backlog/board',
    landmark: 'nav[aria-label="Backlog views"]',
    proves: async (page) => {
      await expect(page.getByText('Live', { exact: true }).first()).toBeVisible({ timeout: 30_000 });
    },
  }),
];

export const shotlist: ShotListSpec = { name: 'mobile', flags: flagsEnabled, shots: [...MOBILE_SHOTS] };

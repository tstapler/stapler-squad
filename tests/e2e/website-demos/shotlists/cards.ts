// @feature website-demos
// One still per feature card on the website (website/src/content/feature-media.json maps each
// card heading to the shot name here; website/tests/unit/card-shots.test.ts keeps the two in
// step). A new card needs one entry here and one in feature-media.json, nothing else. Needs
// every tour scenario seeded (record-website-demos.sh --scenario all). Nothing is persisted.
import { expect, test, type Page } from '@playwright/test';
import { GATE_APPROVE, GATE_DENY, raiseApproval, showApproval } from '../approval';
import { ROW as CARD, SEARCH, closeFilters, groupBy, openFilters, openSession, searchedFor, showDiffColumn, terminalConnected, widenList } from '../dashboard';
import { all, atLeast, onScreen, seen, visible } from '../proofs';
import { fillDemoRule, provesDemoRule, showCustomRules } from '../rules';
import type { ShotListSpec, ShotSpec } from '../scene';

const QUEUE = '[data-testid="review-queue"]';
const RULES_PAGE = 'text=Approval Rules';
const ANALYTICS = 'h2:has-text("Approval Analytics")';
const NOTIFICATIONS = '[data-testid="notifications-content"]';
const FANOUT = '[data-testid="fanout-comparison"]';
const INSPECT = '[data-testid="inspect-toggle"]';
const BROWSER_VIEW = 'canvas[aria-label="Remote browser display"]';
const REFACTOR = 'refactor-session-store';
const VARIANTS = ['pricing-cache-variant-a', 'pricing-cache-variant-b', 'pricing-cache-variant-c'];
/** The server reads ~/.claude history at start-up and keeps that reading this long. */
const HISTORY_CACHE_MS = 5 * 60_000;

/** No row on screen lacks `text`, and at least `min` rows are listed. */
const onlyRows = (text: RegExp, min: number) => async (page: Page) => {
  await atLeast(page.locator(CARD).filter({ hasText: text }), min, `rows matching ${text}`);
  await expect(page.locator(CARD).filter({ hasNotText: text })).toHaveCount(0);
};

/** Picks the Add to cart button of the previewed page, so the still shows an inspection. */
async function inspectElement(page: Page): Promise<void> {
  await openSession(page, 'storefront-preview', /browser/i);
  await expect(page.locator(INSPECT)).toBeEnabled({ timeout: 60_000 });
  const view = page.locator(BROWSER_VIEW);
  await expect(view).toBeVisible();
  const box = await view.boundingBox();
  if (!box) throw new Error('browser view has no box');
  await page.locator(INSPECT).click();
  await page.mouse.click(box.x + box.width * 0.14, box.y + box.height * 0.61);
}

async function waitForHistory(page: Page): Promise<void> {
  test.setTimeout(test.info().timeout + HISTORY_CACHE_MS + 60_000);
  await expect(async () => {
    await page.reload();
    await expect(page.getByText(/History \([1-9]\d* of/)).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: HISTORY_CACHE_MS + 30_000, intervals: [15_000] });
}

async function openClaudeMd(page: Page): Promise<void> {
  await page.getByRole('button', { name: /CLAUDE\.md/ }).first().click();
  // This section prints the capture host's names and addresses.
  await page.getByRole('heading', { name: /Network & Remote Access/ }).evaluate((h) => {
    (h.parentElement as HTMLElement).style.display = 'none';
  });
}

interface CardShot {
  /** The card heading in docs/features.md. */
  heading: string;
  spec: ShotSpec;
}

export const CARD_SHOTS: readonly CardShot[] = [
  {
    heading: 'Dashboard',
    spec: {
      name: '01-dashboard',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        // Opening a session acknowledges its prompt, so earlier tours leave nothing waiting.
        await raiseApproval(page);
        await page.reload();
        await widenList(page);
        await showDiffColumn(page);
      },
      proves: seen('feature/repository-interface', /Approve Tool Use|Needs Approval|Input Needed/i, '+24'),
    },
  },
  {
    heading: 'Live Terminal Streaming',
    spec: {
      name: 'live-terminal',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await openSession(page, REFACTOR, /terminal/i);
        await terminalConnected(page);
      },
      proves: seen('Connected'),
    },
  },
  {
    heading: 'Browser Element Inspector',
    spec: { name: 'browser-inspector', route: '/', landmark: CARD, prepare: inspectElement, proves: seen(/^Element at/) },
  },
  {
    heading: 'Diff Viewer',
    spec: { name: 'diff-viewer', route: '/', landmark: CARD, prepare: (page) => openSession(page, REFACTOR, /diff/i), proves: seen('2 files changed', 'store/sessions_test.go') },
  },
  {
    heading: 'Notifications',
    spec: {
      name: 'notifications',
      route: '/notifications',
      landmark: NOTIFICATIONS,
      prepare: (page) => page.getByText('Build failed').first().evaluate((el) => el.scrollIntoView({ block: 'center' })),
      proves: seen('Build failed', 'storefront-dark-mode'),
    },
  },
  {
    heading: 'Instant Search',
    spec: {
      name: '02-search-payment',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await page.locator(SEARCH).first().fill('payment');
      },
      proves: searchedFor('payment'),
    },
  },
  {
    heading: 'Status Filtering',
    spec: {
      name: '03-needs-approval',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await openFilters(page);
        await page.getByRole('checkbox', { name: 'Show only sessions needing approval' }).check();
        await closeFilters(page);
      },
      proves: all(onlyRows(/Approve Tool Use|Input Needed/, 1), seen('Approve Tool Use')),
    },
  },
  {
    heading: 'Tag-Based Grouping',
    spec: {
      name: '04-group-by-tag',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await groupBy(page, 'tag');
        await closeFilters(page);
      },
      proves: visible('button[aria-label="Collapse API category"]', 'button[aria-label="Collapse Auth category"]'),
    },
  },
  {
    heading: 'Bulk Actions',
    spec: {
      name: 'bulk-actions',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await page.getByRole('button', { name: 'Enter select mode' }).click();
        for (const i of [0, 1, 2]) await page.locator('[data-testid="session-row-checkbox"]').nth(i).click();
      },
      proves: async (page) => {
        await expect(page.getByRole('toolbar', { name: 'Bulk session actions' })).toContainText(/3 of \d+ selected/);
      },
    },
  },
  {
    heading: 'Review Queue',
    spec: { name: '05-review-queue', route: '/review-queue', landmark: QUEUE, prepare: showApproval, proves: visible(GATE_APPROVE, GATE_DENY) },
  },
  { heading: 'Auto-Approval Rules', spec: { name: '06-rules', route: '/rules', landmark: RULES_PAGE, prepare: showCustomRules, proves: seen('Ask before git push', 'Allow go test') } },
  { heading: 'Custom Rules', spec: { name: '07-add-rule', route: '/rules', landmark: RULES_PAGE, prepare: fillDemoRule, proves: provesDemoRule } },
  {
    heading: 'Approval Analytics',
    spec: {
      name: 'approval-analytics',
      route: '/rules',
      landmark: RULES_PAGE,
      prepare: (page) => page.locator(ANALYTICS).first().evaluate((el) => el.scrollIntoView({ block: 'start' })),
      proves: async (page) => {
        const total = page.getByText('Total decisions').first();
        await onScreen(total, 'analytics total');
        await expect(total.locator('..')).toContainText(/[1-9]\d*/);
      },
    },
  },
  {
    heading: 'History Search',
    spec: {
      name: 'history-search',
      route: '/history',
      landmark: 'h1:has-text("History")',
      prepare: async (page) => {
        await waitForHistory(page);
        await page.getByText('Fix the flaky checkout test').first().click();
      },
      proves: seen(/History \([1-9]\d* of/, 'Rebuild the stale search index'),
    },
  },
  { heading: 'Logs Viewer', spec: { name: 'logs-viewer', route: '/logs', landmark: 'h1:has-text("Application Logs")', proves: seen(/Showing [1-9]\d* of/) } },
  {
    heading: 'Config Viewer',
    spec: {
      name: 'config-viewer',
      route: '/settings?tab=config-files',
      landmark: 'h2:has-text("Config Files")',
      prepare: openClaudeMd,
      proves: async (page) => {
        await expect(page.locator('body')).toContainText('Shop engineering notes');
        await expect(page.getByText(/Detected hostnames/i)).toBeHidden();
      },
    },
  },
  {
    heading: 'Parallel Fan-Out',
    spec: {
      name: 'parallel-fan-out',
      route: '/fanout?groupId=demo-pricing',
      landmark: FANOUT,
      proves: async (page) => {
        for (const v of VARIANTS) await expect(page.locator(`section[aria-label="${v}"]`)).toContainText(/1 file changed/);
      },
    },
  },
  {
    // Each variant sits on its own branch in its own worktree; the rows print both.
    heading: 'Isolated Git Workspaces',
    spec: {
      name: '08-final',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await groupBy(page, 'branch');
        await closeFilters(page);
        await page.locator(SEARCH).first().fill('pricing-cache');
      },
      proves: onlyRows(/\/worktrees\/pricing-cache-variant-/, 3),
    },
  },
];

export const shotlist: ShotListSpec = { name: 'cards', shots: CARD_SHOTS.map((c) => c.spec) };

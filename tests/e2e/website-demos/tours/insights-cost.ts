// @feature website-demos
// Seeded by the `insights` scenario: Claude JSONL transcripts under <test-dir>/claude-projects, which the server aggregates into spend and findings.
import { expect, type Locator, type Page } from '@playwright/test';
import { caption } from '../recorder';
import { hold } from '../hold';
import { onScreen, seen } from '../proofs';
import type { Scene } from '../scene';

const FINDINGS = '[data-testid="findings-panel"]';
const ACTIVITY = '[data-testid="activity-breakdown-table"]';
const MODEL_VIEW_TOGGLE = '[aria-label="Model over time view"]';
const WEEK = 'button:has-text("Last 7 days")';
const DAILY = 'Daily Spend (USD)';

// Vertical wheel scroll only: scrollIntoView would also shift the wide page sideways and hide the nav.
async function scrollDownTo(page: Page, target: Locator, margin = 80): Promise<void> {
  const top = () => target.first().evaluate((el) => el.getBoundingClientRect().top);
  await page.mouse.move(700, 400);
  await page.mouse.wheel(0, Math.max(0, (await top()) - margin));
  await expect.poll(top).toBeLessThan(margin + 120);
}

async function lastWeek(page: Page): Promise<void> {
  await page.locator(WEEK).click();
  await expect(page.getByText(/^\$[1-9]/).first()).toBeAttached({ timeout: 30_000 });
}

/** Totals at the top of the window, the daily chart under them. */
async function showDailySpend(page: Page): Promise<void> {
  await lastWeek(page);
  await page.getByText(DAILY).waitFor({ state: 'attached' });
  await scrollDownTo(page, page.getByText(DAILY), 120);
  await expect(page.locator('.recharts-line-curve').first()).toBeAttached();
}

const provesDaily = seen(DAILY);

export const scene: Scene = {
  name: 'insights-cost',
  title: 'See where the spend goes',
  landing: { path: '/insights', landmark: FINDINGS },
  quotes: ['Insights', 'Spend by Model Over Time', 'Waste Findings'],
  seeded: 'db',
  scenes: async (page, clip) => {
    await page.goto('/insights');
    await page.getByRole('heading', { name: 'Insights', level: 1 }).waitFor({ timeout: 30_000 });
    await lastWeek(page);
    await clip.ready();
    await caption(page, 'Findings point at sessions worth a second look');
    await hold(page, 800);

    await showDailySpend(page);
    await caption(page, 'Daily spend over the last seven days');
    await hold(page, 800);

    await scrollDownTo(page, page.getByRole('heading', { name: 'Spend by Model Over Time' }));
    await caption(page, 'Spend by model, over time');
    await hold(page, 800);

    await scrollDownTo(page, page.locator(ACTIVITY));
    await caption(page, 'Break spend down by kind of work');
    await hold(page, 800);
  },
  shots: [
    { name: 'insights-cost-1', route: '/insights', landmark: 'h1:has-text("Insights")', prepare: showDailySpend, proves: provesDaily },
    {
      name: 'insights-cost-2',
      route: '/insights',
      landmark: 'h1:has-text("Insights")',
      prepare: async (page) => {
        await lastWeek(page);
        await scrollDownTo(page, page.locator(MODEL_VIEW_TOGGLE));
      },
      proves: seen('Spend by Model Over Time'),
      annotations: [{ selector: MODEL_VIEW_TOGGLE, n: 1 }],
    },
    {
      name: 'insights-cost-3',
      route: '/insights',
      landmark: FINDINGS,
      prepare: lastWeek,
      proves: seen(/over the [\d,]+ ceiling/, /Cache hit rate \d+% is below/, /tokens of context/),
      annotations: [{ selector: FINDINGS, n: 1 }],
    },
    {
      name: 'insights-cost-4',
      route: '/insights',
      landmark: 'h1:has-text("Insights")',
      prepare: async (page) => {
        await lastWeek(page);
        await page.locator(ACTIVITY).first().waitFor({ state: 'attached' });
        await scrollDownTo(page, page.locator(ACTIVITY), 120);
      },
      proves: async (page) => {
        await onScreen(page.locator(ACTIVITY), 'activity table');
        await expect(page.locator(ACTIVITY)).toContainText('Feature Dev');
      },
      annotations: [{ selector: ACTIVITY, n: 1 }],
    },
  ],
};

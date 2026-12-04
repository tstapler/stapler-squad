// @feature website-demos
// Seeded over RPC by the `automation` scenario: tagging rules and two saved workflows, one of
// them on a cron schedule (which is what makes it a trigger).
import { expect, type Page } from '@playwright/test';
import { caption } from '../recorder';
import { hold } from '../hold';
import { all, seen, visible } from '../proofs';
import type { Scene } from '../scene';

const TRIGGERS = '[data-testid="triggers-panel"]';
const WORKFLOWS_TITLE = 'h1:has-text("Workflows")';
const TAGGING_TAB = '[data-testid="tagging-rules-tab"]';
const TAGGING_PANEL = '[data-testid="tagging-rules-panel"]';
const CRON = 'role=textbox[name=/Cron expression/]';

async function openSchedule(page: Page): Promise<void> {
  await page.getByRole('row').filter({ hasText: 'Nightly dependency check' }).getByRole('button', { name: 'Edit' }).click();
  await expect(page.locator(CRON)).toHaveValue('0 3 * * *');
}

/** With the sidebar open the workflow table's last column is cut off. */
async function widenTable(page: Page): Promise<void> {
  const collapse = page.getByTitle('Collapse navigation');
  if (await collapse.isVisible()) await collapse.click();
}

async function openTaggingRules(page: Page): Promise<void> {
  await page.locator(TAGGING_TAB).click();
  await page.locator(TAGGING_PANEL).waitFor();
}

export const scene: Scene = {
  name: 'automation-rules',
  title: 'Let rules do the routine work',
  landing: { path: '/triggers', landmark: TRIGGERS },
  quotes: ['Tag payments work', 'Tag infra work'], // quotes are checked on the final page only
  seeded: 'rpc',
  scenes: async (page, clip) => {
    await page.goto('/triggers');
    await page.locator(TRIGGERS).waitFor({ timeout: 30_000 });
    await clip.ready();
    await openSchedule(page);
    await caption(page, 'A cron trigger starts a session on a schedule');
    await hold(page, 800);
    await page.getByRole('button', { name: /^cancel$/i }).click();

    await page.goto('/workflows');
    await page.locator(WORKFLOWS_TITLE).waitFor();
    await widenTable(page);
    await caption(page, 'A workflow is a saved session preset you can run again');
    await hold(page, 800);

    await page.goto('/rules');
    await openTaggingRules(page);
    await caption(page, 'Tagging rules label new sessions for you');
    await hold(page, 800);
  },
  shots: [
    { name: 'automation-rules-1', route: '/triggers', landmark: TRIGGERS, prepare: openSchedule, proves: visible(CRON), annotations: [{ selector: CRON, n: 1 }] },
    { name: 'automation-rules-2', route: '/workflows', landmark: WORKFLOWS_TITLE, prepare: widenTable, proves: seen('@review-then-merge', '@nightly-dependency-check') },
    {
      name: 'automation-rules-3',
      route: '/rules',
      landmark: TAGGING_TAB,
      prepare: openTaggingRules,
      proves: all(seen('Tag payments work', 'Tag infra work')),
      annotations: [{ selector: TAGGING_TAB, n: 1 }],
    },
  ],
};

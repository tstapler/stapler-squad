// @feature website-demos
// Seeded by the `fanout` scenario (tests/demo/scenario/fanout.go): three variants of one prompt,
// each a session in its own worktree with its own uncommitted change.
import { expect, type Page } from '@playwright/test';
import { caption } from '../recorder';
import { hold } from '../hold';
import { onScreen } from '../proofs';
import type { Scene } from '../scene';

const ROUTE = '/fanout?groupId=demo-pricing';
const COMPARISON = '[data-testid="fanout-comparison"]';
const VARIANTS = ['pricing-cache-variant-a', 'pricing-cache-variant-b', 'pricing-cache-variant-c'];
const variant = (name: string) => `section[aria-label="${name}"]`;
const CONFIRM = /confirm: merge this variant/i;

async function threeDiffs(page: Page): Promise<void> {
  for (const v of VARIANTS) await expect(page.locator(variant(v))).toContainText('pricing/cache.go', { timeout: 30_000 });
}

async function pickB(page: Page): Promise<void> {
  await page.getByRole('region', { name: VARIANTS[1] }).getByRole('button', { name: /pick as winner/i }).click();
  await expect(page.getByRole('button', { name: CONFIRM })).toBeVisible();
}

export const scene: Scene = {
  name: 'fanout-compare',
  title: 'Try three approaches, keep the best',
  landing: { path: '/fanout', landmark: COMPARISON },
  quotes: ['Compare variants', 'Pick as winner'],
  seeded: 'rpc',
  scenes: async (page, clip) => {
    await page.goto(ROUTE);
    await expect(page.locator('[data-testid^="fanout-column-"]')).toHaveCount(3, { timeout: 30_000 });
    await threeDiffs(page);
    await clip.ready();
    await caption(page, 'One prompt, three variants, each in its own worktree');
    await hold(page, 800);

    await page.locator(variant(VARIANTS[2])).scrollIntoViewIfNeeded();
    await caption(page, 'Read the diffs side by side');
    await hold(page, 800);

    await pickB(page);
    await caption(page, 'Pick a winner; nothing merges until you confirm');
    await hold(page, 800); // never confirm: the demo must not merge anything
  },
  shots: [
    {
      name: 'fanout-compare-1',
      route: ROUTE,
      landmark: COMPARISON,
      proves: threeDiffs,
      annotations: VARIANTS.map((v, i) => ({ selector: `${variant(v)} >> text="${v}"`, n: i + 1 })),
    },
    {
      name: 'fanout-compare-2',
      route: ROUTE,
      landmark: variant(VARIANTS[2]),
      proves: async (page) => {
        await threeDiffs(page);
        await onScreen(page.locator(variant(VARIANTS[2])).getByText('pricing/cache.go'), 'third diff');
      },
    },
    {
      name: 'fanout-compare-3',
      route: ROUTE,
      landmark: COMPARISON,
      prepare: async (page) => {
        await threeDiffs(page);
        await pickB(page);
      },
      proves: (page) => onScreen(page.getByRole('button', { name: CONFIRM }), 'confirm button'),
    },
  ],
};

// @feature website-demos
// Seeded by the `history` scenario: Claude history and conversation files in the server's HOME.
// The tour opens Resume and cancels it; nothing is started.
import { expect, type Page } from '@playwright/test';
import { HISTORY_TITLE, openEntry, openResume, resumeDialog, waitForHistory } from '../history';
import { hold } from '../hold';
import { all, inDialog, onScreen, seen } from '../proofs';
import { caption } from '../recorder';
import type { Scene } from '../scene';

const ENTRY = 'Fix the flaky checkout test';
const REPLY = /I pinned the clock/;
const DATE = 'role=combobox[name="Filter by date"]';
const CONTENT_SEARCH = 'input[placeholder="Search conversation content..."]';

async function fullText(page: Page, delay = 0): Promise<void> {
  await page.getByRole('button', { name: /Full-Text/ }).click();
  const search = page.locator(CONTENT_SEARCH);
  await search.pressSequentially('index', { delay });
  await search.press('Enter');
  await expect(page.getByText(/2 results found/)).toBeVisible();
}

async function thisWeek(page: Page): Promise<void> {
  await page.locator(DATE).selectOption('week');
  await expect(page.getByText(/History \(6 of 8 entries\)/)).toBeVisible();
}

async function showReply(page: Page): Promise<void> {
  await openEntry(page, ENTRY);
  await page.getByText(REPLY).scrollIntoViewIfNeeded();
}

export const scene: Scene = {
  name: 'pick-up-where-you-left-off',
  title: 'Pick up where you left off',
  landing: { path: '/history', landmark: HISTORY_TITLE },
  quotes: ['Fix the flaky checkout test'],
  seeded: 'rpc',
  scenes: async (page, clip) => {
    await page.goto('/history');
    await waitForHistory(page);
    await clip.ready();

    await fullText(page, 90);
    await caption(page, 'Full-text search looks inside your conversations');
    await hold(page, 800);

    await page.getByRole('button', { name: /Metadata/ }).click();
    await thisWeek(page);
    await caption(page, 'Narrow the list by date');
    await hold(page, 800);

    await showReply(page);
    await caption(page, 'Open an entry to read how it ended');
    await hold(page, 800);

    await openResume(page);
    await caption(page, 'Resume starts a new session that continues it');
    await page.getByRole('button', { name: 'Cancel' }).click();
    await expect(resumeDialog(page)).toBeHidden();
    await caption(page, 'Cancel, and nothing is started');
    await hold(page, 800);
  },
  shots: [
    {
      name: 'pick-up-where-you-left-off-1', route: '/history',
      landmark: HISTORY_TITLE,
      prepare: async (page) => {
        await waitForHistory(page);
        await fullText(page);
      },
      proves: seen(/2 results found/, /high-water mark/),
      annotations: [{ selector: CONTENT_SEARCH, n: 1 }],
    },
    {
      name: 'pick-up-where-you-left-off-2', route: '/history',
      landmark: HISTORY_TITLE,
      prepare: async (page) => {
        await waitForHistory(page);
        await thisWeek(page);
      },
      proves: seen(/History \(6 of 8 entries\)/, ENTRY),
      annotations: [{ selector: DATE, n: 1 }],
    },
    {
      name: 'pick-up-where-you-left-off-3', route: '/history',
      landmark: HISTORY_TITLE,
      prepare: async (page) => {
        await waitForHistory(page);
        await showReply(page);
      },
      proves: all(seen(REPLY), (page) => onScreen(page.getByRole('button', { name: /Resume/ }), 'resume button')),
    },
    {
      name: 'pick-up-where-you-left-off-4', route: '/history',
      landmark: HISTORY_TITLE,
      prepare: async (page) => {
        await waitForHistory(page);
        await openEntry(page, ENTRY);
        await openResume(page);
      },
      proves: inDialog('Resume Session', '/demo/shop/checkout-service'),
    },
  ],
};

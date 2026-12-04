// @feature website-demos
// Tour 3: keep many agents manageable: search, group by tag, the board with swimlanes, and
// tagging rules. Needs the `default`, `dashboard` and `automation` scenarios (tags, categories,
// two tagging rules). Nothing is persisted.
import { expect, type Page } from '@playwright/test';
import { caption, typeSlowly } from '../recorder';
import { hold } from '../hold';
import { GROUP_BY, ROW as CARD, SEARCH, closeFilters, groupBy, searchedFor, widenList } from '../dashboard';
import { all, seen, visible } from '../proofs';
import type { Scene } from '../scene';

const VIEW_BOARD = '[data-testid="session-view-mode-board"]';
const VIEW_LIST = '[data-testid="session-view-mode-list"]';
const BOARD_GROUPING = '[data-testid="board-grouping-select"]';
const TAGGING_TAB = '[data-testid="tagging-rules-tab"]';
const API_GROUP = 'button[aria-label="Collapse API category"]';

async function search(page: Page): Promise<void> {
  await widenList(page);
  await typeSlowly(page, SEARCH, 'payment');
}

async function board(page: Page): Promise<void> {
  await widenList(page);
  await page.locator(VIEW_BOARD).first().click();
  await page.locator(BOARD_GROUPING).first().waitFor();
}

export const scene: Scene = {
  name: 'organise-at-scale',
  title: 'Dozens of agents, still in order',
  landing: { path: '/', landmark: CARD },
  scenes: async (page, clip) => {
    await page.goto('/');
    await widenList(page);
    await clip.ready();
    await page.mouse.move(1240, 700);
    await hold(page, 800);
    await typeSlowly(page, SEARCH, 'payment');
    await caption(page, 'Search narrows the list as you type');
    await page.locator(SEARCH).first().clear();

    await groupBy(page, 'tag');
    await closeFilters(page);
    await expect(page.locator(API_GROUP)).toBeVisible();
    await caption(page, 'Group by tag; a session shows under each of its tags');

    await page.locator(VIEW_BOARD).first().click();
    await page.locator(BOARD_GROUPING).first().waitFor();
    await caption(page, 'The board lays agents out by status');
    await page.locator(VIEW_LIST).first().click();

    await page.goto('/rules');
    await page.locator(TAGGING_TAB).first().click();
    await expect(page.getByText('Tag payments work').first()).toBeVisible();
    await caption(page, 'Tagging rules sort new sessions for you');
    await hold(page, 600);
  },
  shots: [
    {
      name: 'organise-at-scale-1',
      route: '/',
      landmark: CARD,
      prepare: search,
      proves: searchedFor('payment'),
      annotations: [{ selector: SEARCH, n: 1 }],
    },
    {
      name: 'organise-at-scale-2',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await widenList(page);
        await groupBy(page, 'tag');
      },
      proves: all(visible(API_GROUP, GROUP_BY), seen('feature/stripe-webhooks')),
      annotations: [{ selector: GROUP_BY, n: 1 }],
    },
    {
      name: 'organise-at-scale-3',
      route: '/',
      landmark: CARD,
      prepare: board,
      proves: seen(/^running$/i, /^paused$/i),
      annotations: [
        { selector: BOARD_GROUPING, n: 1 },
        { selector: VIEW_BOARD, n: 2 },
      ],
    },
    {
      name: 'organise-at-scale-4',
      route: '/rules',
      landmark: TAGGING_TAB,
      prepare: async (page) => {
        await page.locator(TAGGING_TAB).first().click();
      },
      proves: seen('Tag payments work', 'Tag infra work'),
      annotations: [{ selector: TAGGING_TAB, n: 1 }],
    },
  ],
};

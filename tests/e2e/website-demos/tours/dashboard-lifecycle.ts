// @feature website-demos
// Tour 1 (hero): the whole session lifecycle on one dashboard. Needs the `default`, `dashboard`
// and `approvals` scenarios seeded (record-website-demos.sh --scenario all). Nothing is
// persisted: the omnibar is opened and dismissed without creating a session.
import { expect, type Page } from '@playwright/test';
import { caption } from '../recorder';
import { hold } from '../hold';
import { ROW as CARD, SEARCH, openSession, showDiffColumn, terminalConnected, widenList } from '../dashboard';
import { all, seen, visible } from '../proofs';
import type { Scene } from '../scene';

const NEW_SESSION = 'button[aria-label="Create new session"]';
const OMNIBAR = '[data-testid="omnibar-modal"]';
const SOURCE_INPUT = '[role="combobox"][aria-label="Session source input"]';
const SESSION_NAME = 'input[placeholder="my-feature-session"]';
const SELECTED_TAB = 'button[role="tab"][aria-selected="true"]';
const REFACTOR = 'refactor-session-store';

async function listWithDiffs(page: Page): Promise<void> {
  await widenList(page);
  await showDiffColumn(page);
}

/** A name typed in keeps the dialog free of its "name is empty" warning. */
async function openOmnibar(page: Page): Promise<void> {
  await page.locator(NEW_SESSION).first().click();
  await page.locator(OMNIBAR).waitFor();
  await page.locator(SESSION_NAME).fill('checkout-load-test');
  await expect(page.getByText('Session name is empty')).toBeHidden();
}

export const scene: Scene = {
  name: 'dashboard-lifecycle',
  title: 'Every agent, one dashboard',
  landing: { path: '/', landmark: CARD },
  quotes: ['2 files changed'], // read from the clip's last screen, the Diff tab
  scenes: async (page, clip) => {
    await page.goto('/');
    await listWithDiffs(page);
    await clip.ready();
    await page.mouse.move(1240, 700); // park the pointer off the content
    await hold(page, 800);
    await caption(page, 'Every agent you run, in one list');

    await openOmnibar(page);
    await caption(page, 'Start a new agent from the omnibar');
    await page.keyboard.press('Escape'); // creation mode first returns to discovery
    await page.keyboard.press('Escape');
    await page.locator(OMNIBAR).waitFor({ state: 'hidden' });

    await openSession(page, REFACTOR, /terminal/i);
    await terminalConnected(page);
    await caption(page, 'Watch the live terminal of any running agent');

    await page.getByRole('tab', { name: /diff/i }).first().click();
    await expect(page.getByText('2 files changed')).toBeVisible();
    // The clip ends here: reloading the list would film its loading skeleton.
    await caption(page, 'Review what it changed before it ships');
    await hold(page, 1_200);
  },
  shots: [
    {
      name: 'dashboard-lifecycle-1',
      route: '/',
      landmark: CARD,
      prepare: listWithDiffs,
      proves: seen('Approve Tool Use', '+24'),
      annotations: [
        { selector: CARD, n: 1 },
        { selector: SEARCH, n: 2 },
      ],
    },
    {
      name: 'dashboard-lifecycle-2',
      route: '/',
      landmark: CARD,
      prepare: openOmnibar,
      proves: visible(SOURCE_INPUT, SESSION_NAME),
      annotations: [{ selector: SOURCE_INPUT, n: 1 }],
    },
    {
      name: 'dashboard-lifecycle-3',
      route: '/',
      landmark: CARD,
      prepare: async (page) => {
        await openSession(page, REFACTOR, /terminal/i);
        await terminalConnected(page);
      },
      proves: seen('Connected'),
      annotations: [{ selector: SELECTED_TAB, n: 1 }],
    },
    {
      name: 'dashboard-lifecycle-4',
      route: '/',
      landmark: CARD,
      prepare: (page) => openSession(page, REFACTOR, /diff/i),
      proves: all(seen('2 files changed', 'store/sessions_test.go')),
      annotations: [{ selector: SELECTED_TAB, n: 1 }],
    },
  ],
};

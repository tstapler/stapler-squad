// @feature website-demos
// Seeded over RPC by the `notifications` scenario. The clip marks activity read, so each still
// first sends a fresh notification of its own.
import { expect, type Page } from '@playwright/test';
import { caption } from '../recorder';
import { hold } from '../hold';
import { all, seen, visible } from '../proofs';
import type { Scene } from '../scene';

const CONTENT = '[data-testid="notifications-content"]';
const UNREAD = '[data-testid="notifications-unread-badge"]';
const RECENT_ACTIVITY = '[data-testid="collapsible-header-recent-activity"]';
const MARK_ALL_READ = '[data-testid="notifications-mark-all-read"]';
const FINISHED = 'Session finished';

async function sendFinished(page: Page): Promise<void> {
  const res = await page.request.post('/api/session.v1.SessionService/SendNotification', {
    data: { sessionId: 'search-index-rebuild', notificationType: 'NOTIFICATION_TYPE_TASK_COMPLETE', title: FINISHED, message: 'search-index-rebuild finished rebuilding the index.' },
  });
  expect(res.ok(), await res.text()).toBe(true);
  await page.reload();
  await page.locator(CONTENT).waitFor();
}

const filter = (page: Page, name: 'All' | 'Task') => page.getByRole('button', { name, exact: true }).click();

// Idle warnings pile up in Recent activity, so finished work is found through the Task filter.
async function showFinished(page: Page): Promise<void> {
  await filter(page, 'Task');
  const finished = page.getByText(FINISHED).first();
  if (!(await finished.isVisible())) await page.locator(RECENT_ACTIVITY).click();
  await expect(finished).toBeVisible();
}

// Marking activity read leaves approvals and questions unread (they need a decision), so the
// badge drops to their count instead of disappearing.
async function markAllRead(page: Page): Promise<void> {
  const before = await page.locator(UNREAD).textContent();
  await page.locator(MARK_ALL_READ).click();
  await expect(page.locator(UNREAD)).not.toHaveText(before ?? '');
}

export const scene: Scene = {
  name: 'attention-notifications',
  title: 'Know which agent needs you',
  landing: { path: '/notifications', landmark: CONTENT },
  quotes: ['Approval needed', FINISHED, 'Waiting for input'],
  seeded: 'rpc',
  scenes: async (page, clip) => {
    await page.goto('/notifications');
    await page.locator(CONTENT).waitFor({ timeout: 30_000 });
    await sendFinished(page);
    await clip.ready();
    await caption(page, 'What needs a decision comes first');
    await showFinished(page);
    await caption(page, 'Filter by Task to find finished work');
    await hold(page, 800);
    await filter(page, 'All');

    await page.locator(UNREAD).evaluate((el) => el.scrollIntoView({ block: 'center' }));
    await expect(page.locator(UNREAD)).toBeVisible();
    await caption(page, 'The unread count tells you how much is waiting');
    await hold(page, 800);

    await markAllRead(page);
    await caption(page, 'Mark the activity read; what needs a decision stays unread');
    await hold(page, 800);
  },
  shots: [
    {
      name: 'attention-notifications-1',
      route: '/notifications',
      landmark: CONTENT,
      prepare: async (page) => {
        await sendFinished(page);
        await showFinished(page);
      },
      proves: seen(FINISHED, /search-index-rebuild finished/),
      annotations: [{ selector: 'role=button[name="Task"s]', n: 1 }],
    },
    {
      name: 'attention-notifications-2',
      route: '/notifications',
      landmark: CONTENT,
      prepare: sendFinished,
      proves: all(visible(UNREAD), async (page) => expect(page.locator(UNREAD)).toHaveText(/[1-9]/)),
      annotations: [{ selector: UNREAD, n: 1 }],
    },
    {
      name: 'attention-notifications-3',
      route: '/notifications',
      landmark: CONTENT,
      prepare: async (page) => {
        await sendFinished(page);
        await markAllRead(page);
      },
      proves: all(visible(UNREAD), seen('Approval needed', /^Needs a decision/i)),
    },
  ],
};

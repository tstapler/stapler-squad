/** A real idle bash session opened on a phone, in the review queue or the workspace view, soft keys shown. */
import { execFileSync } from 'child_process';
import { expect, type Page } from '@playwright/test';
import { SessionClient } from './session-client';
import { baseUrl, tmuxSocket } from './base-url';
import { ReviewQueuePage } from '../pages/ReviewQueuePage';

export function tmux(...args: string[]): string {
  return execFileSync('tmux', ['-L', tmuxSocket()!, ...args], { encoding: 'utf8' });
}

/** Rows tmux was last resized to for this session: what the terminal can actually show. */
export function paneRows(sessionTitle: string): number {
  const panes = tmux('list-panes', '-a', '-F', '#{session_name} #{pane_height}');
  return Number(panes.split('\n').find((line) => line.includes(sessionTitle))?.split(' ')[1] ?? 0);
}

async function openLive(page: Page, open: (id: string, title: string) => Promise<void>, run: (title: string) => Promise<void>): Promise<void> {
  const client = new SessionClient(baseUrl());
  const title = `e2e-keys-${Date.now()}`;
  const { id } = await client.createIdleSession(title, '/tmp');
  try {
    await client.waitForSessionsActive([title], 20000);
    await page.addInitScript((sid) => localStorage.setItem(`stapler-squad-mobile-keyboard-visible-${sid}`, 'true'), id);
    await open(id, title);
    await expect(page.getByTestId('terminal-connection-status')).toHaveText('Connected', { timeout: 15000 });
    await run(title);
  } finally {
    await client.deleteSession(id, true).catch(() => {});
  }
}

export function openLiveDetail(page: Page, run: (title: string) => Promise<void>): Promise<void> {
  return openLive(page, async (id, title) => {
    const queue = new ReviewQueuePage(page);
    await queue.mockQueue([{ sessionId: id, sessionName: title }]);
    await queue.forceDenseFlag(true);
    await queue.open();
    await queue.row(id).tap();
  }, run);
}

export function openLiveWorkspace(page: Page, run: (title: string) => Promise<void>): Promise<void> {
  return openLive(page, async (id) => {
    await page.goto(`${baseUrl()}/?session=${id}`, { waitUntil: 'domcontentloaded' });
  }, run);
}

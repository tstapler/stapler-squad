// @feature website-demos
// The Logs Viewer still. The server's own log carries host names, network names and
// whatever failed on the capture machine, so the page is served fixed fictional rows.
import { expect, type Page } from '@playwright/test';
import { seen } from './proofs';

export const LOG_ROUTE = '**/api/session.v1.SessionService/GetLogs';
const ROWS = '[data-testid^="log-row-"]';
const MIN_ROWS = 8;
/** Never on this still, whatever produced the rows. */
export const UNPUBLISHABLE = /\.ts\.net\b|[a-z0-9]\.local\b|\.internal\b|\/home\/|\/Users\/|\/tmp\/|\bERROR\b|\bFATAL\b|panic:/;

export const DEMO_LOGS: readonly { level: 'INFO' | 'DEBUG' | 'WARNING'; message: string; source: string }[] = [
  { level: 'INFO', message: 'session created title=refactor-session-store program=claude', source: 'session_service.go:214' },
  { level: 'INFO', message: 'git worktree ready branch=feature/repository-interface', source: 'worktree.go:88' },
  { level: 'INFO', message: 'tmux session started title=refactor-session-store', source: 'tmux.go:152' },
  { level: 'DEBUG', message: 'terminal stream attached session=refactor-session-store cols=120 rows=32', source: 'stream.go:97' },
  { level: 'INFO', message: 'approval requested session=storefront-dark-mode tool=Bash', source: 'approval.go:131' },
  { level: 'INFO', message: 'approval rule matched rule="Allow go test" decision=allow', source: 'rules.go:76' },
  { level: 'WARNING', message: 'session waiting for input title=storefront-dark-mode idle=5m', source: 'review_queue.go:203' },
  { level: 'INFO', message: 'notification delivered type=approval session=storefront-dark-mode', source: 'notify.go:64' },
  { level: 'DEBUG', message: 'diff stats refreshed session=refactor-session-store files=2 added=24', source: 'diff.go:58' },
  { level: 'INFO', message: 'workflow scheduled slug=nightly-worktree-cleanup cron="0 3 * * *"', source: 'scheduler.go:119' },
  { level: 'INFO', message: 'backlog item moved item="Add order export" to=review', source: 'backlog.go:342' },
  { level: 'INFO', message: 'session paused title=pricing-cache-variant-c worktree=removed branch=kept', source: 'lifecycle.go:171' },
];

/**
 * The GetLogs reply: newest first, one row a minute back from `now`. A `startTime` inside the rows'
 * range is honoured, or the live tail's re-reads repeat them; one outside it is ignored, so a stale
 * reference time cannot empty the first load.
 */
export function logsReply(now: Date, startTime?: string) {
  const all = DEMO_LOGS.map((row, i) => ({ ...row, timestamp: new Date(now.getTime() - (i + 1) * 60_000).toISOString() }));
  const since = Date.parse(startTime ?? '');
  const inRange = since > Date.parse(all[all.length - 1].timestamp) && since <= Date.parse(all[0].timestamp);
  const entries = inRange ? all.filter((e) => Date.parse(e.timestamp) >= since) : all;
  return { entries, totalCount: entries.length, hasMore: false };
}

export async function showDemoLogs(page: Page): Promise<void> {
  const now = new Date(process.env.DEMO_REF_TIME ?? Date.now());
  await page.route(LOG_ROUTE, (route) => route.fulfill({ json: logsReply(now, route.request().postDataJSON()?.startTime) }));
  await page.reload();
  // By content, not position: the viewer's row order is its own choice.
  await expect(page.locator(ROWS).filter({ hasText: DEMO_LOGS[0].message })).toBeVisible();
}

/** Every row on screen is a fixture row, so nothing from the server's log is in the still. */
export async function provesDemoLogs(page: Page): Promise<void> {
  await seen(`Showing ${DEMO_LOGS.length} of ${DEMO_LOGS.length} log entries`)(page);
  const rows = await page.locator(ROWS).allInnerTexts();
  expect(rows.length, 'log rows on screen').toBeGreaterThanOrEqual(MIN_ROWS);
  const foreign = rows.filter((text) => !DEMO_LOGS.some((row) => text.includes(row.message)));
  expect(foreign, 'rows that did not come from the fixture').toEqual([]);
  for (const text of rows) expect(text).not.toMatch(UNPUBLISHABLE);
  await expect(page.getByTestId('logs-error-banner')).toHaveCount(0);
}

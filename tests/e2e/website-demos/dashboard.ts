// @feature website-demos
import type { Page } from '@playwright/test';

/** The dashboard's session list is pane/window based; its rows carry this test id (there are no cards). */
export const ROW = '[data-testid="session-row"]';
export const SEARCH = 'input[aria-label="Search sessions"]';
// The aria-label carries a "(keyboard: G)" suffix, so match the prefix.
export const GROUP_BY = 'select[aria-label^="Group sessions by"]';

/** The grouping, status and approval filters sit behind the Filters toggle. */
export async function openFilters(page: Page): Promise<void> {
  await page.getByRole('button', { name: /^Filters/ }).click();
  await page.locator(GROUP_BY).waitFor();
}

export async function groupBy(page: Page, value: 'tag' | 'branch'): Promise<void> {
  await openFilters(page);
  await page.locator(GROUP_BY).selectOption(value);
}

/** On a phone the window shows one pane at a time; panes are picked from the "Switch pane" sheet. */
export const PANE_SWITCHER = 'role=button[name=/^Switch pane/]';

export async function showPane(page: Page, title: string): Promise<void> {
  await page.locator(PANE_SWITCHER).tap();
  // An option's name also carries branch and program, so match on the title it contains.
  await page.getByRole('dialog', { name: 'Switch pane' }).getByRole('option').filter({ hasText: title }).first().tap();
}

export async function showSessionList(page: Page): Promise<void> {
  await showPane(page, 'Sessions');
  await page.locator(ROW).first().waitFor();
}

/** The terminal tab shows a loading overlay until its stream connects and paints; capture only the live view. */
export async function terminalConnected(page: Page): Promise<void> {
  await page.getByText('Connected', { exact: true }).first().waitFor({ timeout: 30_000 });
  await page
    .getByText(/^(Initializing terminal|Starting session|Loading terminal content)\.\.\.$/)
    .first()
    .waitFor({ state: 'hidden', timeout: 30_000 });
  // "Connected" can show for an instant before a drop; capture only a view that is still connected and clear of failure text.
  await page
    .getByText(/Reconnecting \(attempt|Terminal unavailable|^Disconnected$/)
    .first()
    .waitFor({ state: 'hidden', timeout: 10_000 });
  await page.getByText('Connected', { exact: true }).first().waitFor({ timeout: 10_000 });
}

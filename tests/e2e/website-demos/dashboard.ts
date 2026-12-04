// @feature website-demos
import { expect, type Page } from '@playwright/test';
import { all, onScreen, seen, type Proof } from './proofs';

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

export async function closeFilters(page: Page): Promise<void> {
  await page.getByRole('button', { name: /^Filters/ }).click();
  await expect(page.locator(GROUP_BY)).toBeHidden();
}

/** A session no search term used in captures matches, so its absence proves the list narrowed. */
export const UNRELATED_ROW = 'feature/repository-interface';

// A row can match on its title or tags, which it does not print, so rows are not checked for the term.
export const searchedFor = (query: string) => async (page: Page) => {
  await expect(page.locator(SEARCH).first()).toHaveValue(query);
  await expect(page.locator(ROW).filter({ hasText: UNRELATED_ROW })).toHaveCount(0);
  await expect(page.locator(ROW).filter({ hasText: query }).nth(1)).toBeVisible();
};

const EMPTY_PANE = '[data-testid^="pane-choose-session"]';

/** The home layout opens an empty second pane; closing it gives the list the whole window. */
export async function widenList(page: Page): Promise<void> {
  await page.locator(ROW).first().waitFor();
  if ((await page.locator(EMPTY_PANE).count()) === 0) return;
  await page.getByRole('button', { name: 'Close pane' }).nth(1).click();
  await expect(page.locator(EMPTY_PANE)).toHaveCount(0);
}

export async function showDiffColumn(page: Page): Promise<void> {
  const columns = page.getByRole('button', { name: /Columns/ }).first();
  await columns.click();
  await page.getByRole('checkbox', { name: 'Diff', exact: true }).check();
  await columns.click();
}

/** Opens a session's tab and gives its pane the whole window. */
export async function openSession(page: Page, text: string, tab: RegExp): Promise<void> {
  await page.locator(ROW).filter({ hasText: text }).first().click();
  await page.getByRole('tab', { name: tab }).first().click();
  await page.getByRole('button', { name: 'Close pane' }).first().click();
  await expect(page.locator(ROW)).toHaveCount(0);
  await page.locator('button[role="tab"][aria-selected="true"]').first().waitFor();
}

/** A row of the Diff tab's file tree; it prints only the name, so it is found by its full-path title. */
const diffTreeFile = (file: string) => `[data-testid="diff-tree-file"][title="${file}"]`;

const REFACTOR_FILES = ['store/sessions.go', 'store/sessions_test.go'];

/** The seeded refactor's Diff tab: the totals, both changed files in the tree, and the first file's diff lines. */
export const showsRefactorDiff: Proof = all(
  seen('2 files changed', REFACTOR_FILES[0]),
  ...REFACTOR_FILES.map((file): Proof => (page) => onScreen(page.locator(diffTreeFile(file)), file)),
  // The row element is display: contents and has no box, so its cells are what can be on screen.
  (page) => onScreen(page.locator('[data-testid="diff-line"] > *'), 'a diff line'),
);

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

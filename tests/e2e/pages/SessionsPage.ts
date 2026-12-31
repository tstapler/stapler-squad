import { Page, Locator, expect } from '@playwright/test';

/**
 * A session in either view. List rows show the branch instead of the title
 * (SessionRow.tsx `displayName`), so rows are matched by their aria-label.
 */
export function sessionEntry(page: Page, title: string): Locator {
  const escaped = title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return page
    .getByTestId('session-card')
    .filter({ hasText: title })
    .or(page.getByTestId('session-row').and(page.getByLabel(new RegExp(`^Session .*${escaped}.*, status:`))));
}

/** List filters, including "Group sessions by", sit behind a collapsed "Filters" toggle. */
export async function openSessionFilters(page: Page): Promise<void> {
  const toggle = page.getByRole('button', { name: /^Filters/ }).first();
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
}

export class SessionsPage {
  readonly page: Page;
  readonly searchInput: Locator;
  readonly statusFilter: Locator;
  readonly groupBySelect: Locator;
  readonly newSessionButton: Locator;
  readonly createSessionSubmitButton: Locator;

  constructor(page: Page) {
    this.page = page;
    this.searchInput = page.locator('input[aria-label="Search sessions"]').first();
    this.statusFilter = page.locator('select[aria-label="Filter by status"]').first();
    this.groupBySelect = page.getByLabel('Group sessions by').first();
    this.newSessionButton = page.getByRole('button', { name: /new session/i }).first();
    this.createSessionSubmitButton = page.getByTestId('omnibar-create-session-button');
  }

  async goto() {
    await this.page.goto('/');
    await this.page.waitForLoadState('domcontentloaded');
  }

  async waitForSessionList() {
    await this.page.waitForSelector('[data-testid="session-list"], .session-list', { timeout: 10000 });
  }

  /** On a phone only one pane shows: pick the "Sessions" pane in the pane switcher sheet. */
  async showSessionListPaneOnPhone() {
    await this.page.getByRole('button', { name: /^Switch pane/ }).tap();
    await this.page.getByRole('dialog', { name: 'Switch pane' }).getByRole('option', { name: 'Sessions', exact: true }).tap();
  }

  getSessionCard(title: string): Locator {
    return sessionEntry(this.page, title);
  }

  getSessionCards(): Locator {
    return this.page.locator('[data-testid="session-card"], [data-testid="session-row"]');
  }

  /**
   * Creates a temporary (no-git) plain-shell session via the Omnibar and
   * waits for the app to navigate to it. A plain "bash" program is used
   * instead of a real AI CLI so the session is cheap and its lifecycle is
   * fully controllable from the test — mirrors
   * session-completion-summary.spec.ts's creation flow.
   *
   * Returns the new session's id, parsed out of the resulting
   * `/?session=<id>` URL, so callers (e.g. connection-count-indicator.spec.ts)
   * can open that same session from a second browser context/tab.
   */
  async createBashSession(namePrefix: string): Promise<string> {
    // Explicit, generous timeout (default actionTimeout is 10s): shortly after
    // first paint this button is still re-rendered once by a client-side nav
    // hydration pass, which can detach-and-remount the exact DOM node
    // Playwright resolved a moment earlier ("element was detached from the
    // DOM, retrying" in the trace). Playwright already retries the click
    // against the freshly-resolved locator when this happens, so the fix is
    // budget, not logic — under load (slow CPU, cold JS parse/hydrate) a
    // single retry cycle can itself take several seconds, and the default
    // 10s window isn't always enough for the retry to land.
    await this.newSessionButton.click({ timeout: 20000 });
    await this.page.getByRole('radio', { name: /temporary \(no git\)/i }).click({ timeout: 15000 });

    const sessionTitle = `${namePrefix}-${Date.now()}`;
    await this.page.getByRole('textbox', { name: /^Session Name/ }).fill(sessionTitle);

    await this.page.getByText('Advanced Options').click();
    await this.page.getByLabel('Program', { exact: true }).selectOption('bash');

    const createRequest = this.page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST',
    );
    await this.createSessionSubmitButton.click();
    await createRequest;

    await this.page.waitForURL(/[?&]session=/, { timeout: 15000 });
    const url = new URL(this.page.url());
    const sessionId = url.searchParams.get('session');
    expect(sessionId).not.toBeNull();
    return sessionId!;
  }

  /**
   * Creates a temporary (no-git) session with the "pi" program preset via the
   * Omnibar (Epic 6.2 Story 6.2.1) — mirrors createBashSession's flow, but
   * selects "pi" instead of "bash" and returns the exact `program` value sent
   * on the CreateSession request so callers can assert against it directly,
   * rather than re-deriving it from the resulting session's rendered label.
   *
   * Callers must enable the `pi-support` feature flag (e.g. via
   * UpdateFeatureFlag) before navigating to the page — "pi" is only rendered
   * as a picker option when the flag is on (Story 3.1.1's "opt-in
   * invisibility" requirement).
   */
  async createPiSession(namePrefix: string): Promise<{ sessionId: string; program: string }> {
    await this.newSessionButton.click({ timeout: 20000 });
    await this.page.getByRole('radio', { name: /temporary \(no git\)/i }).click({ timeout: 15000 });

    const sessionTitle = `${namePrefix}-${Date.now()}`;
    await this.page.getByRole('textbox', { name: /^Session Name/ }).fill(sessionTitle);

    await this.page.getByText('Advanced Options').click();
    await this.page.getByLabel('Program', { exact: true }).selectOption('pi');

    const createRequest = this.page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST',
    );
    await this.createSessionSubmitButton.click();
    const request = await createRequest;
    const program = request.postDataJSON().program as string;

    await this.page.waitForURL(/[?&]session=/, { timeout: 15000 });
    const url = new URL(this.page.url());
    const sessionId = url.searchParams.get('session');
    expect(sessionId).not.toBeNull();
    return { sessionId: sessionId!, program };
  }
}

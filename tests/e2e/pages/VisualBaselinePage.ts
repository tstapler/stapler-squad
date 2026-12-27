/**
 * Pins the data a screenshot of `/` depends on. A CI shard shares one server across many specs, so seeded ages,
 * session order and whatever earlier specs left behind would otherwise drift the pixels.
 */
import { expect, type Locator, type Page } from '@playwright/test';

/** Unary reads answered with an empty message, so the page renders as a fresh install. */
const EMPTY_READS = [
  'SessionService/ListSessions',
  'SessionService/GetReviewQueue',
  'SessionService/GetNotificationHistory',
  'SessionService/ListPendingApprovals',
  'SessionService/ListProjects',
  'SessionService/ListWorkflows',
  'BacklogService/ListStuckBacklogItems',
  'BacklogService/GetSessionBacklogIndex',
  'InsightsService/GetInsightsSummary',
];

export class VisualBaselinePage {
  /** Text that changes with every build or host. */
  readonly masks: Locator[];

  constructor(private readonly page: Page) {
    this.masks = [page.getByTestId('build-provenance'), page.getByTestId('tymuxd-version')];
  }

  async open(): Promise<void> {
    for (const rpc of EMPTY_READS) {
      await this.page.route(`**/api/session.v1.${rpc}`, (route) =>
        route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }),
      );
    }
    // A routed socket that never connects to the server: it opens and stays silent.
    await this.page.routeWebSocket(/\/api\/session\.v1\.\w+\/Watch\w+/, () => {});
    await this.page.goto('/');
    await expect(this.page.getByRole('heading', { name: 'Sessions (0)' })).toBeVisible();
  }

  async openOmnibar(): Promise<void> {
    await this.page.keyboard.press('Meta+k');
    await expect(this.page.getByRole('combobox', { name: 'Session source input' })).toBeVisible();
  }
}

/**
 * Pins the data a screenshot of `/` depends on. A CI shard shares one server across many specs, so seeded ages,
 * session order and whatever earlier specs left behind would otherwise drift the pixels.
 */
import { expect, type Page } from '@playwright/test';

/** Unary reads answered with an empty message, so the page renders as a fresh install. */
const EMPTY_READS = [
  'SessionService/ListSessions',
  'SessionService/GetTmuxVersionStatus',
  'SessionService/GetReviewQueue',
  'SessionService/GetNotificationHistory',
  'SessionService/ListPendingApprovals',
  'SessionService/ListProjects',
  'SessionService/ListWorkflows',
  'BacklogService/ListStuckBacklogItems',
  'BacklogService/GetSessionBacklogIndex',
  'InsightsService/GetInsightsSummary',
];

/** Other specs toggle flags on the shared server, and flags add or remove sidebar entries. */
const PINNED_FLAGS = { flags: [{ name: 'changelog', enabled: true }] };

export class VisualBaselinePage {
  constructor(private readonly page: Page) {}

  async open(): Promise<void> {
    for (const rpc of EMPTY_READS) {
      await this.page.route(`**/api/session.v1.${rpc}`, (route) =>
        route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }),
      );
    }
    await this.page.route('**/api/session.v1.SessionService/GetFeatureFlags', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(PINNED_FLAGS) }),
    );
    // A routed socket that never connects to the server: it opens and stays silent.
    await this.page.routeWebSocket(/\/api\/session\.v1\.\w+\/Watch\w+/, () => {});
    await this.page.goto('/');
    await expect(this.page.getByRole('heading', { name: 'Sessions (0)' })).toBeVisible();
    // The heading renders while the list is still loading; this text only renders once it has loaded empty.
    await expect(this.page.getByText('No sessions yet')).toBeVisible();
  }

  async openOmnibar(): Promise<void> {
    await this.page.keyboard.press('Meta+k');
    await expect(this.page.getByRole('combobox', { name: 'Session source input' })).toBeVisible();
  }
}

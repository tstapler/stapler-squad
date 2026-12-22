import { expect, type Locator, type Page } from "@playwright/test";
import { baseUrl, slotTmp } from "../helpers/base-url";

const BASE_URL = baseUrl();

export type QueueFixtureItem = {
  sessionId: string;
  sessionName: string;
  /** Hook-backed approval when set; otherwise a stuck row (idle items are filtered from the queue by design). */
  command?: string;
  riskLevel?: string;
  /** A finished row with commits ahead and a diverged branch: the widest set of row extras (badge plus Create PR). */
  complete?: boolean;
  /** An informational (low-priority) completed row; with `lastMessage` it carries the server's ask snippet. */
  informational?: boolean;
  lastMessage?: string;
};

function reviewQueueResponse(items: QueueFixtureItem[]) {
  return {
    reviewQueue: {
      totalItems: items.length,
      items: items.map((it) => ({
        sessionId: it.sessionId,
        sessionName: it.sessionName,
        reason: it.informational ? "ATTENTION_REASON_TASK_COMPLETE" : it.complete ? "ATTENTION_REASON_TASK_COMPLETE" : it.command ? "ATTENTION_REASON_APPROVAL_PENDING" : "ATTENTION_REASON_STALE",
        ...(it.complete ? { hasCommitsAhead: true, branchDivergedFromBase: true } : {}),
        priority: it.command ? "PRIORITY_HIGH" : it.informational ? "PRIORITY_LOW" : "PRIORITY_MEDIUM",
        ...(it.lastMessage ? { askSnippet: it.lastMessage } : {}),
        detectedAt: new Date(Date.now() - 7 * 60_000).toISOString(),
        context: it.command ? "Claude Code file permission prompt" : "No activity for 14m0s - session may be stuck or waiting",
        program: "claude",
        branch: "main",
        path: slotTmp("e2e-repo"),
        tags: [],
        category: "",
        metadata: it.command
          ? {
              pending_approval_id: `appr-${it.sessionId}`,
              tool_name: "Bash",
              tool_input_command: it.command,
              ...(it.riskLevel ? { risk_level: it.riskLevel } : {}),
            }
          : {},
      })),
      byPriority: {},
      byReason: {},
      averageAgeSeconds: "0",
      oldestItemId: items[0]?.sessionId ?? "",
      oldestAgeSeconds: "0",
    },
  };
}

/** Page object for /review-queue with a fabricated queue and a forced dense-layout flag. */
export class ReviewQueuePage {
  constructor(private readonly page: Page) {}

  readonly loaded = () => this.page.getByTestId("review-queue-loaded");
  readonly frame = () => this.page.getByTestId("queue-mode-frame");
  readonly row = (sessionId: string): Locator => this.page.getByTestId(`review-item-${sessionId}`);
  readonly approve = (sessionId: string): Locator => this.page.getByTestId(`approve-${sessionId}`);
  readonly strip = (): Locator => this.page.getByTestId("queue-strip");
  readonly tray = (): Locator => this.page.getByTestId("queue-list-tray");
  readonly trayApprove = (sessionId: string): Locator => this.page.getByTestId(`queue-approve-${sessionId}`);
  readonly filterButton = (): Locator => this.page.getByTestId("queue-strip-filter");
  readonly filterSheet = (): Locator => this.page.getByTestId("queue-filter-sheet");
  readonly detailPane = (): Locator => this.page.getByTestId("queue-detail-pane");
  readonly tabStops = (): Locator => this.page.locator('[data-testid^="review-item-"][tabindex="0"]');
  readonly rows = (): Locator => this.page.locator('[data-testid^="review-item-"]');

  async mockQueue(items: QueueFixtureItem[]): Promise<void> {
    await this.page.route("**/api/session.v1.SessionService/GetReviewQueue", (route) => route.fulfill({ json: reviewQueueResponse(items) }));
    // The panel falls back to the GetReviewQueue poll when the push stream is unavailable.
    await this.page.route("**/api/session.v1.SessionService/WatchReviewQueue", (route) => route.abort());
    // page.route never sees a WebSocket upgrade: without this the real server's snapshot (sessions left by earlier
    // specs on the shared worker server) leaks into the mocked queue.
    await this.page.routeWebSocket("**/api/session.v1.SessionService/WatchReviewQueue", (ws) => ws.close({ code: 1000 }));
  }

  /** Answers ListAllPendingGuidanceRequests with `request_owner_action` questions, each tied to a backlog item. */
  async mockOwnerActions(questions: { id: string; itemId: string; text: string }[]): Promise<void> {
    await this.page.route("**/ListAllPendingGuidanceRequests", (route) =>
      route.fulfill({ json: { requests: questions.map((q) => ({ id: q.id, scope: "backlog-item", itemId: q.itemId, questionText: `[Owner action] ${q.text}` })) } }));
  }

  /** Answers GetFeatureFlags with the server's real flags, overriding review_queue_dense_layout. */
  async forceDenseFlag(enabled: boolean): Promise<void> {
    await this.page.route("**/api/session.v1.SessionService/GetFeatureFlags", async (route) => {
      const response = await route.fetch();
      const body = (await response.json()) as { flags?: { name: string }[] };
      const flags = (body.flags ?? []).filter((f) => f.name !== "review_queue_dense_layout");
      flags.push({ name: "review_queue_dense_layout", enabled, scopes: [] } as { name: string });
      await route.fulfill({ response, json: { ...body, flags } });
    });
  }

  /** Distance in CSS px from the top of the page to the first queue row: the chrome above it. */
  async chromeAboveFirstRow(sessionId: string): Promise<number> {
    const box = await this.row(sessionId).boundingBox();
    if (!box) throw new Error(`row ${sessionId} has no box`);
    return Math.round(box.y);
  }

  async open(): Promise<void> {
    await this.page.addInitScript(() => localStorage.setItem("stapler-squad:onboarded", "true"));
    await this.page.goto(`${BASE_URL}/review-queue`, { waitUntil: "domcontentloaded" });
    await expect(this.loaded()).toBeAttached({ timeout: 10_000 });
  }
}

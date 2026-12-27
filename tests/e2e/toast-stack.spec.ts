// @feature notification-toast-stack
/**
 * Capped toast deck on desktop (Stories 3.3, 3.4, 3.10): at most 3 cards, a
 * "+N more" chip, and one "Move all to tray" control that clears the deck without
 * deleting or reading anything. Notifications go through SendNotification, so the
 * server records history exactly as it does for a real producer. The second describe
 * runs the deck over a real terminal: it leaves the terminal alone (TD-10, XA-10), steps
 * clear of the open tray (TD-12) and of the cursor and scrollbar (TD-15).
 */
import { test, expect, type APIRequestContext } from '@playwright/test';
import {
  InlineActionRow,
  NotificationTray,
  ToastDeck,
  holdToastEntrances,
  installWebSocketSendCounter,
  markAllNotificationsRead,
  openNotificationTray,
  openTerminalSession,
  readTerminalFacts,
  sendNotification,
  sendOnceStreamLive,
  toastOverTray,
  watchStreamLive,
  waitForIdleFrames,
  webSocketSends,
} from './pages/NotificationPanel';
import { profiles } from './helpers/viewport-profiles';
import { baseUrl } from './helpers/base-url';

const BASE_URL = baseUrl();
const ONBOARDED_KEY = 'stapler-squad:onboarded';

test.use(profiles.V1.use);

interface HistoryRow {
  id: string;
  // Proto JSON omits an empty string, so ambient server notifications with no session arrive without it.
  sessionId?: string;
  isRead?: boolean;
  isPendingDecision?: boolean;
}

async function historyFor(request: APIRequestContext, prefix: string): Promise<HistoryRow[]> {
  const response = await request.post(`${BASE_URL}/api/session.v1.SessionService/GetNotificationHistory`, {
    headers: { 'Content-Type': 'application/json' },
    data: { limit: 200 },
  });
  const body = (await response.json()) as { notifications?: HistoryRow[] };
  return (body.notifications ?? []).filter((n) => n.sessionId?.startsWith(prefix));
}

test.describe('toast stack (desktop)', () => {
  test.beforeEach(async ({ page }) => {
    await page.addInitScript((key) => localStorage.setItem(key, 'true'), ONBOARDED_KEY);
  });

  test('toast_stack_should_show_exactly_3_toasts_and_chip_plus7_when_10_errors_seeded', async ({ page, request }) => {
    const prefix = `toast-cap-${Date.now()}`;
    const deck = new ToastDeck(page);
    watchStreamLive(page);
    await page.goto(BASE_URL, { waitUntil: 'domcontentloaded' });

    // The first send waits for the live stream, so it is delivered exactly once.
    await sendOnceStreamLive(page, async () => {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-0`, type: 'ERROR', title: 'Failure 0' });
    }, [deck.toasts.first()]);

    for (let i = 1; i < 10; i++) {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-${i}`, type: 'ERROR', title: `Failure ${i}` });
    }

    await expect(deck.toasts).toHaveCount(3);
    await expect(deck.chip).toHaveText('+7 more');
    await expect(deck.chip).toHaveAccessibleName('7 more notifications, open tray');
  });

  test('toast_stack_should_show_3_chip_plus4_and_keep_history_when_6_info_1_approval_move_all', async ({ page, request }) => {
    const prefix = `toast-move-${Date.now()}`;
    const deck = new ToastDeck(page);
    const historyMutations: string[] = [];
    page.on('request', (r) => {
      if (/MarkNotificationRead|ClearNotificationHistory/.test(r.url())) historyMutations.push(r.url());
    });
    watchStreamLive(page);
    await page.goto(BASE_URL, { waitUntil: 'domcontentloaded' });

    await sendOnceStreamLive(page, async () => {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-info-0`, type: 'CUSTOM', title: 'Info 0' });
    }, [deck.toasts.first()]);
    for (let i = 1; i < 6; i++) {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-info-${i}`, type: 'CUSTOM', title: `Info ${i}` });
    }
    await sendNotification(request, BASE_URL, {
      sessionId: `${prefix}-approval`,
      type: 'APPROVAL_NEEDED',
      title: 'Approve command?',
      metadata: { approval_id: `${prefix}-appr`, tool_name: 'Bash' },
    });

    await expect(deck.toasts).toHaveCount(3);
    await expect(deck.chip).toHaveText('+4 more');
    await expect(deck.moveAll).toHaveText('Move all to tray (7)');

    await deck.moveAll.click();

    await expect(deck.toasts).toHaveCount(0);
    await expect(deck.undoBar).toContainText('Moved 7 notifications to the tray');
    // The server persists history asynchronously; wait for all seven rows.
    await expect.poll(async () => (await historyFor(request, prefix)).length, { timeout: 10_000 }).toBe(7);
    const rows = await historyFor(request, prefix);
    const approval = rows.find((r) => r.sessionId === `${prefix}-approval`);
    expect(approval?.isRead ?? false).toBe(false);
    expect(approval?.isPendingDecision).toBe(true);
    expect(historyMutations).toEqual([]);
  });
});

test.describe('toast stack beside the open tray (desktop)', () => {
  test('toast_entering_beside_the_open_tray_should_not_take_pointer_hits_over_the_tray', async ({ page, request }) => {
    const prefix = `toast-slide-${Date.now()}`;
    const toast = new ToastDeck(page).toasts.filter({ hasText: 'Slides in' });
    watchStreamLive(page);
    await openNotificationTray(page, BASE_URL);
    await holdToastEntrances(page);

    await sendOnceStreamLive(page, async () => {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-0`, type: 'INPUT_REQUIRED', title: 'Slides in' });
    }, [toast]);

    const frame = await toastOverTray(toast);
    expect(frame.overlapPx, 'the first frame of the slide reaches over the tray').toBeGreaterThan(0);
    expect(frame.takesPointer).toBe(false);
  });
});

test.describe('open tray with a held arrival (desktop)', () => {
  test('new_pill_should_move_no_row_when_an_arrival_is_held_for_an_engaged_card', async ({ page, request }) => {
    const prefix = `pill-slot-${Date.now()}`;
    // Approvals: their rows carry buttons, which is what engagement needs.
    const send = (n: number) =>
      sendNotification(request, BASE_URL, { sessionId: `${prefix}-${n}`, type: 'APPROVAL_NEEDED', title: `${prefix} arrival ${n}`, metadata: { approval_id: `${prefix}-${n}`, tool_name: 'Bash' } });
    await send(0);
    // History is persisted after a coalescing window; the tray must load with the row already there.
    await expect.poll(async () => (await historyFor(request, prefix)).length).toBe(1);
    const tray = await openNotificationTray(page, BASE_URL);
    const card = new InlineActionRow(page, `${prefix}-0`);
    await card.reveal();
    await card.row.getByRole('button').first().focus(); // engaged: arrivals are held behind the pill
    const list = tray.tray.getByRole('tabpanel');
    const before = (await list.boundingBox())!;

    await send(1);
    await expect(tray.tray.getByTestId('tray-new-pill')).toBeVisible();

    expect(await list.boundingBox()).toEqual(before); // UX-AC62: the pill uses the reserved slot and moves no row
    await markAllNotificationsRead(request, BASE_URL);
  });
});

test.describe('toast stack over a terminal (desktop)', () => {
  const MARKER = 'DECK-TERMINAL-MARKER';

  async function seedDeck(page: import('@playwright/test').Page, request: APIRequestContext, prefix: string, count: number) {
    const deck = new ToastDeck(page);
    await sendOnceStreamLive(page, async () => {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-0`, type: 'ERROR', title: 'Failure 0' });
    }, [deck.toasts.first()]);
    for (let i = 1; i < count; i++) {
      await sendNotification(request, BASE_URL, { sessionId: `${prefix}-${i}`, type: 'ERROR', title: `Failure ${i}` });
    }
    await expect(deck.moveAll).toBeVisible();
    return deck;
  }

  test('deck_should_leave_cols_rows_node_overflow_and_frames_unchanged_when_toasts_arrive_move_all_and_undo', async ({ page, request }) => {
    await installWebSocketSendCounter(page);
    watchStreamLive(page);
    const { client, session } = await openTerminalSession(page, BASE_URL, { marker: MARKER, titlePrefix: 'deck-invariants' });
    try {
      const before = await readTerminalFacts(page);
      const overflowBefore = await page.evaluate(() => document.body.style.overflow);
      await waitForIdleFrames(page);
      const sendsBefore = await webSocketSends(page);

      const deck = await seedDeck(page, request, `deck-inv-${Date.now()}`, 5);
      await deck.moveAll.click();
      await expect(deck.toasts).toHaveCount(0);
      await deck.undo.click();
      await expect(deck.toasts.first()).toBeVisible();

      const after = await readTerminalFacts(page);
      expect(after.cols).toBe(before.cols);
      expect(after.rows).toBe(before.rows);
      expect(after.hasProbe).toBe(true);
      expect(await page.evaluate(() => document.body.style.overflow)).toBe(overflowBefore);
      await waitForIdleFrames(page);
      expect((await webSocketSends(page)) - sendsBefore).toBeLessThanOrEqual(2);
    } finally {
      await client.deleteSession(session.id, true);
    }
  });

  test('deck_should_sit_at_least_16px_left_of_the_open_tray_and_stay_visible', async ({ page, request }) => {
    watchStreamLive(page);
    const { client, session } = await openTerminalSession(page, BASE_URL, { marker: MARKER, titlePrefix: 'deck-tray', waitForText: false });
    try {
      const deck = await seedDeck(page, request, `deck-tray-${Date.now()}`, 2);
      const tray = new NotificationTray(page);
      await tray.handle.click();
      await tray.expectOpen();

      await expect
        .poll(async () => {
          const trayBox = await tray.tray.boundingBox();
          const deckBox = await deck.deck.boundingBox();
          return trayBox && deckBox ? trayBox.x - (deckBox.x + deckBox.width) : -1;
        })
        .toBeGreaterThanOrEqual(15);
      await expect(deck.toasts.first()).toBeVisible();
    } finally {
      await client.deleteSession(session.id, true);
    }
  });

  test('deck_should_avoid_the_cursor_cell_and_the_scrollbar_when_the_cursor_is_on_the_last_row', async ({ page, request }) => {
    watchStreamLive(page);
    const { client, session } = await openTerminalSession(page, BASE_URL, { marker: MARKER, titlePrefix: 'deck-cursor' });
    try {
      const textarea = page.getByRole('textbox', { name: 'Terminal input' });
      await textarea.focus();
      // Move the cursor far to the right on the prompt row, inside the bottom-right deck's footprint.
      await page.keyboard.type(' '.repeat(115));
      await expect.poll(async () => (await textarea.boundingBox())?.x ?? 0).toBeGreaterThan(900);

      const deck = await seedDeck(page, request, `deck-cursor-${Date.now()}`, 2);
      await expect(deck.deck).toHaveAttribute('data-placement', 'desktopTopRight');

      // The deck settles into its placement after an entry transition: wait for two consecutive identical
      // bounding boxes (a single sample is mid-transition under CPU contention), then assert on the settled box.
      const cursor = (await textarea.boundingBox())!;
      const cell = { x: cursor.x, y: cursor.y, width: Math.max(cursor.width, 8), height: Math.max(cursor.height, 16) };
      let previous = '';
      await expect
        .poll(async () => {
          const current = JSON.stringify(await deck.deck.boundingBox());
          const settled = current === previous;
          previous = current;
          return settled;
        })
        .toBe(true);
      const deckBox = (await deck.deck.boundingBox())!;
      const overlapsCursor =
        deckBox.x < cell.x + cell.width && deckBox.x + deckBox.width > cell.x && deckBox.y < cell.y + cell.height && deckBox.y + deckBox.height > cell.y;
      expect(overlapsCursor).toBe(false);
      // The xterm scrollbar is the right-most ~15px of the viewport.
      expect(deckBox.x + deckBox.width).toBeLessThanOrEqual(1280 - 15);
    } finally {
      await client.deleteSession(session.id, true);
    }
  });
});

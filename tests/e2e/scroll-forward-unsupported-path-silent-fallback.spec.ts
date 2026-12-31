// @feature app-scrollback-forwarding
/**
 * UX-AC-8: on PathLegacyPerConnection, which cannot forward scrolling, a
 * scroll-up answers from terminal history with no toast, no "another viewer"
 * notice and no app-history surface.
 *
 * A session is pinned onto that path via forceLegacyStreamingPath —
 * config.EffectiveStreamHubEnabled's global default is hub-owned, so this
 * can't be assumed unconditionally.
 */
import { test, expect } from '@playwright/test';
import { SessionDetailPage } from './pages/SessionDetailPage';
import { SessionClient } from './helpers/session-client';
import {
  BASE_URL,
  createAltScreenScrollSession,
  forceLegacyStreamingPath,
  openAndWaitConnected,
  scrollUpAwaitingHistoryReply,
  soloPathBeforeEach,
  soloPathAfterEach,
} from './helpers/scroll-forward-fixture';

test.describe('scroll-forward unsupported-path silent fallback (UX-AC-8)', () => {
  test.beforeEach(soloPathBeforeEach);
  test.afterEach(soloPathAfterEach);

  test('a solo legacy-path scroll-up should answer from terminal history without any notice', async ({
    page,
    request,
  }) => {
    const client = new SessionClient(BASE_URL);
    const title = `e2e-scroll-legacy-fallback-${Date.now()}`;
    const { session } = await createAltScreenScrollSession(client, title);
    await forceLegacyStreamingPath(request, title);
    const detail = new SessionDetailPage(page);
    await detail.gotoSession(session.id);
    await openAndWaitConnected(page, detail);

    await scrollUpAwaitingHistoryReply(page, detail);

    await expect(detail.getScrollBlockedToast()).not.toBeAttached();
    await expect(detail.getTooManyViewersNotice()).not.toBeAttached();
    await expect(detail.getScrollSourceIndicator()).not.toBeAttached();
    await expect(detail.getConnectionCountIndicator()).not.toBeAttached();
  });
});

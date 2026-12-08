// @feature website-demos
// A live approval for captures. The seeded `checkout-release` session shows its prompt on
// demand: the permission hook has to arrive first, or the queue item gets no Approve/Deny.
// The hook is held open; closing the page's context drops it, so nothing is ever approved.
import { expect, type Page } from '@playwright/test';
import { hold } from './hold';

export const GATE_SESSION = 'checkout-release';
export const GATE_ITEM = `[data-testid="review-item-${GATE_SESSION}"]`;
// The buttons are siblings of the item's clickable body, not inside it.
export const GATE_APPROVE = `[data-testid="approve-${GATE_SESSION}"]`;
export const GATE_DENY = `[data-testid="deny-${GATE_SESSION}"]`;
const COMMAND = 'git push origin release/checkout-2.4';

interface QueueItem {
  sessionName?: string;
  metadata?: Record<string, string>;
}

async function rpc<T>(page: Page, method: string, data: unknown): Promise<T> {
  const res = await page.request.post(`/api/session.v1.SessionService/${method}`, { data });
  if (!res.ok()) throw new Error(`${method}: HTTP ${res.status()} ${await res.text()}`);
  return (await res.json()) as T;
}

async function gateItem(page: Page): Promise<QueueItem | undefined> {
  const out = await rpc<{ reviewQueue?: { items?: QueueItem[] } }>(page, 'GetReviewQueue', {});
  return out.reviewQueue?.items?.find((i) => i.sessionName === GATE_SESSION);
}

const type = (page: Page, word: 'prompt' | 'reset') => rpc(page, 'WriteToSession', { sessionId: GATE_SESSION, input: word, pressEnter: true });

const pendingId = async (page: Page) => (await gateItem(page))?.metadata?.pending_approval_id ?? '';

// A queue item that outlives its prompt never picks up a later request, so it is dropped first.
async function clearGate(page: Page): Promise<void> {
  await type(page, 'reset');
  await expect.poll(() => pendingId(page), { message: 'old approval request did not clear', timeout: 60_000 }).toBe('');
  await hold(page, 3_000); // let the reset screen be read, or the old item comes straight back
  if (await gateItem(page)) await rpc(page, 'AcknowledgeSession', { id: GATE_SESSION });
}

/** Leaves the queue holding one answerable approval for GATE_SESSION; the page must be reloaded to show it. */
export async function raiseApproval(page: Page): Promise<void> {
  await clearGate(page);
  void page.request
    .post('/api/hooks/permission-request', {
      headers: { 'X-CS-Session-ID': GATE_SESSION },
      data: { session_id: `demo-gate-${Date.now()}`, cwd: '/demo/shop/checkout-service', hook_event_name: 'PermissionRequest', tool_name: 'Bash', tool_input: { command: COMMAND } },
      timeout: 0,
    })
    .catch(() => undefined); // rejected when the context closes
  await type(page, 'prompt');
  await expect.poll(() => pendingId(page), { message: 'queue item never became answerable', timeout: 60_000 }).not.toBe('');
  await page.clock.setFixedTime(new Date()); // the frozen clock predates this activity, which would age negative
}

/** Opens the Review Queue on an answerable approval, with Approve and Deny on screen. */
export async function showApproval(page: Page): Promise<void> {
  await raiseApproval(page);
  await page.reload();
  const item = page.locator(GATE_ITEM).first();
  const approve = page.locator(GATE_APPROVE).first();
  await expect(approve).toBeVisible({ timeout: 30_000 });
  // The urgent toast would sit on top of the item it duplicates.
  const toTray = page.getByRole('button', { name: /tray$/i }).filter({ hasText: 'Tray' }).first();
  if (await toTray.isVisible()) await toTray.click();
  await expect(item).toBeVisible();
  await approve.evaluate((el) => el.scrollIntoView({ block: 'center' }));
  await expect(approve).toBeInViewport();
  await expect(page.locator(GATE_DENY).first()).toBeInViewport();
}

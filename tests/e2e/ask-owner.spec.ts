// @feature guidance-request:submit-ask, guidance-request:answer
/**
 * `ask_owner` end to end on the isolated server: a batched ask is seeded through the e2e-local
 * debug endpoint (no agent behind it), answered from the `?ask=` link and checked for its effect.
 */
import { test, expect, type APIRequestContext, type Page } from '@playwright/test';
import { baseUrl } from './helpers/base-url';
import { signInAsOwner } from './helpers/local-sign-in';
import { assertReflow, axeAaViolations } from './helpers/a11y';
import { flagEnabled, setFlag } from './helpers/feature-flag';
import { createBacklogItemDirect } from './pages/BacklogMutations';

const BASE_URL = baseUrl();
const JSON_HEADERS = { 'Content-Type': 'application/json' };
const PHONE = { width: 390, height: 844 };

test.describe.configure({ mode: 'serial' });

async function setStage(request: APIRequestContext, scope: string, on: boolean): Promise<void> {
  const response = await request.post(`${BASE_URL}/api/session.v1.SessionService/UpdateFeatureFlag`, {
    headers: JSON_HEADERS,
    data: { name: 'ask_owner', scope, mutation: on ? 'FLAG_MUTATION_SET_ENABLED' : 'FLAG_MUTATION_SET_DISABLED' },
  });
  expect(response.ok(), await response.text()).toBe(true);
}

async function seedAsk(request: APIRequestContext) {
  const tag = `ask-e2e-${Date.now()}`;
  const itemId = await createBacklogItemDirect(request, {
    title: tag,
    status: 'in_progress',
    acCriteria: ['The premise of this criterion is false'],
  });
  const response = await request.post(`${BASE_URL}/api/debug/guidance/seed-ask`, {
    headers: JSON_HEADERS,
    data: {
      item_id: itemId,
      title: `${tag} needs three answers`,
      context: { markdown: 'Seeded by the e2e suite.' },
      questions: [
        { id: 'store', kind: 'single', prompt: 'Which store?', options: ['SQLite', 'Postgres'], recommended: ['SQLite'] },
        { id: 'note', kind: 'text', prompt: 'Anything else?' },
        { id: 'waive', kind: 'waive_criterion', prompt: 'Waive the first criterion?', criterion: 0, recommended: ['waive'] },
      ],
    },
  });
  expect(response.ok(), await response.text()).toBe(true);
  const { id } = (await response.json()) as { id: string };
  return { id, itemId };
}

async function criterionStatus(request: APIRequestContext, itemId: string): Promise<string> {
  const response = await request.post(`${BASE_URL}/api/session.v1.BacklogService/GetBacklogItem`, {
    headers: JSON_HEADERS,
    data: { itemId },
  });
  expect(response.ok(), await response.text()).toBe(true);
  const { item } = (await response.json()) as { item: { acceptanceCriteria: { status?: string }[] } };
  return item.acceptanceCriteria[0].status ?? '';
}

const ownerInboxLinks = (page: Page) => page.getByRole('link', { name: 'Owner Inbox', includeHidden: true });

/** Opens the ask's link and picks an answer for all three questions. */
async function openAndAnswer(page: Page, id: string, itemId: string) {
  await page.goto(`${BASE_URL}/review-queue?ask=${id}`);
  const card = page.getByTestId(`needs-you-card-item:${itemId}`);
  await expect(card).toBeVisible();
  await expect(page).not.toHaveURL(/ask=/);
  const waive = card.getByTestId(`ask-choice-${id}:waive-waive`);
  // The recommended option is preselected, but never a waiver.
  await expect(card.getByTestId(`ask-choice-${id}:store-SQLite`)).toHaveAttribute('aria-pressed', 'true');
  await expect(waive).toHaveAttribute('aria-pressed', 'false');
  await card.getByTestId(`ask-text-${id}:note`).fill('Keep the migration reversible.');
  await waive.click();
  await expect(card.getByTestId('ask-submit')).toHaveText('Submit 3 of 3');
  return card;
}

test.describe('ask_owner', () => {
  let backlogWasOn = false;

  test.beforeAll(async ({ request }) => {
    backlogWasOn = await flagEnabled(request, 'backlog');
    await setFlag(request, 'backlog', true);
    // The backlog RPC gate re-reads config from disk, so it lags the flag write.
    await expect
      .poll(async () => (await request.post(`${BASE_URL}/api/session.v1.BacklogService/ListPipelineModes`, { headers: JSON_HEADERS, data: {} })).ok())
      .toBe(true);
    await setStage(request, 'stage:ui', true);
    await setStage(request, 'stage:effects', true);
  });

  test.afterAll(async ({ request }) => {
    // The pool server outlives this file.
    await setStage(request, 'stage:effects', false);
    await setStage(request, 'stage:ui', false);
    await setFlag(request, 'backlog', backlogWasOn);
  });

  test('one Submit answers every question and applies the waiver', async ({ page, context, request }) => {
    await signInAsOwner(context);
    await page.setViewportSize(PHONE);
    const { id, itemId } = await seedAsk(request);
    const card = await openAndAnswer(page, id, itemId);

    expect(await assertReflow(page)).toEqual([]);
    expect(await axeAaViolations(page, '[data-testid="needs-you-cards"]')).toEqual([]);
    await card.getByTestId('ask-submit').click();

    await expect(card.getByTestId(`ask-result-${id}:store`)).toContainText('Answered');
    await expect(card.getByTestId(`ask-result-${id}:note`)).toContainText('Keep the migration reversible.');
    await expect(card.getByTestId(`ask-result-${id}:waive`)).toContainText('Applied');
    await expect(card.getByTestId('ask-submit')).toHaveCount(0);
    expect(await criterionStatus(request, itemId)).toBe('waived');
  });

  test('a browser that is not signed in is refused and keeps its answers', async ({ page, request }) => {
    const { id, itemId } = await seedAsk(request);
    const card = await openAndAnswer(page, id, itemId);

    await card.getByTestId('ask-submit').click();

    // The submit is held behind the sign-in prompt; cancelling it sends nothing.
    const signIn = page.getByRole('dialog', { name: 'Sign in to continue' });
    await expect(signIn).toBeVisible();
    await signIn.getByRole('button', { name: 'Cancel' }).click();

    await expect(card.getByTestId(`ask-result-${id}:waive`)).toContainText('Not sent');
    await expect(card.getByTestId(`ask-text-${id}:note`)).toHaveValue('Keep the migration reversible.');
    expect(await criterionStatus(request, itemId)).not.toBe('waived');
  });

  test('stage:ui moves the Owner Inbox into the Review Queue', async ({ page, request }) => {
    await page.goto(`${BASE_URL}/owner-inbox`);
    await expect(page).toHaveURL(/\/review-queue/);
    await expect(ownerInboxLinks(page)).toHaveCount(0);

    await setStage(request, 'stage:ui', false);
    await page.goto(`${BASE_URL}/owner-inbox`);
    await expect(ownerInboxLinks(page).first()).toBeAttached();
    await expect(page).toHaveURL(/\/owner-inbox/);
  });
});

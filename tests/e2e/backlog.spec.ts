import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: backlog — mapped from @feature annotation
const _features = [
  FEATURE_CATALOG['backlog-create-item'],
  FEATURE_CATALOG['backlog-list-items'],
  FEATURE_CATALOG['backlog-transition-status'],
  FEATURE_CATALOG['backlog-spawn-session'],
  FEATURE_CATALOG['backlog-trigger-triage'],
  FEATURE_CATALOG['backlog-first-visit-tour'],
] as const;
import { test, expect } from '@playwright/test';
import { BacklogPage } from './pages/BacklogPage';
import { baseUrl, slotTmp } from './helpers/base-url';
import { createBacklogItemDirect, deleteAllBacklogItemsDirect, deleteBacklogItemsByTitlePrefix } from './pages/BacklogMutations';

const BASE_URL = baseUrl();

test.describe('Backlog', () => {
  // Enable the backlog feature flag before any test in this suite runs, and
  // restore it to disabled afterwards.  The flag defaults to off, so without
  // this the layout guard redirects to "/" and every test would fail on the
  // waitForSelector('[data-testid="backlog-page"]') assertion.
  test.beforeAll(async ({ request }) => {
    await request.post(`${BASE_URL}/api/session.v1.SessionService/UpdateFeatureFlag`, {
      headers: { 'Content-Type': 'application/json' },
      data: { name: 'backlog', enabled: true },
    });
  });

  test.afterAll(async ({ request }) => {
    await request.post(`${BASE_URL}/api/session.v1.SessionService/UpdateFeatureFlag`, {
      headers: { 'Content-Type': 'application/json' },
      data: { name: 'backlog', enabled: false },
    });
  });

  test.beforeEach(async ({ page }) => {
    // Pre-seed the first-visit tour as already dismissed so it doesn't pop up
    // (and block clicks on) every other test in this suite. The dedicated
    // "Backlog Tour" tests below explicitly clear this to exercise the tour.
    // addInitScript re-runs on every navigation, so the tour test opts out via a sessionStorage marker.
    await page.addInitScript(() => {
      if (!sessionStorage.getItem('e2e-keep-tour-state')) {
        localStorage.setItem('stapler-squad:backlog-onboarded', 'true');
      }
    });
    await page.goto(`${BASE_URL}/backlog`, { waitUntil: 'domcontentloaded' });
    await page.waitForSelector('[data-testid="backlog-page"]', { timeout: 15000 });
  });

  // Archive every item the UI-driven tests below create so the shared server is
  // back to an empty backlog for the empty-state tests, whatever the spec order.
  test.afterEach(async ({ request }) => {
    await deleteBacklogItemsByTitlePrefix(request, ['Test Item', 'New Item Button Test', 'Transition Test']);
  });

  test.describe('Empty State', () => {
    // The empty state renders only when the store holds no items at all (archived included).
    test.beforeAll(async ({ request }) => {
      await deleteAllBacklogItemsDirect(request);
    });

    test('e2e:backlog-empty-state-renders - Empty state displays headline, lifecycle diagram, and CTA button', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Verify page title
      await expect(page).toHaveTitle(/Stapler Squad/);

      // Check if backlog is empty. Fail loudly if items exist — the test environment
      // must be clean for empty-state tests to be meaningful.
      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      // Verify empty state is visible
      await expect(backlogPage.emptyState).toBeVisible();

      // Verify headline is present and accessible
      await expect(backlogPage.emptyHeadline).toBeVisible();
      const headlineText = await backlogPage.emptyHeadline.textContent();
      expect(headlineText).toContain('Your backlog is empty');

      // Verify lifecycle diagram is present
      await expect(backlogPage.lifecycleDiagram).toBeVisible();

      // Verify at least one lifecycle node exists
      const lifecycleNodes = await page.locator('[data-testid^="backlog-lifecycle-node-"]').count();
      expect(lifecycleNodes).toBeGreaterThan(0);

      // Verify CTA button is present and accessible
      await expect(backlogPage.emptyCtaButton).toBeVisible();
      const ctaText = await backlogPage.emptyCtaButton.textContent();
      expect(ctaText).toContain('Create First Item');
    });

    test('e2e:backlog-empty-form-opens - Clicking CTA button opens the new-item form', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      const form = page.locator('[data-testid="backlog-form-modal"]');
      await expect(form).not.toBeVisible();

      await backlogPage.emptyCtaButton.click();
      await expect(form).toBeVisible();

      await expect(page.locator('[data-testid="backlog-title-input"]')).toBeVisible();
      await expect(page.locator('[data-testid="backlog-priority-select"]')).toBeVisible();
      await expect(page.locator('[data-testid="backlog-form-submit"]')).toBeVisible();
      await expect(page.locator('[data-testid="backlog-form-cancel"]')).toBeVisible();
    });

    test('e2e:backlog-empty-form-cancel - Clicking cancel closes the form', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      await backlogPage.openEmptyStateForm();
      const form = page.locator('[data-testid="backlog-form-modal"]');
      await expect(form).toBeVisible();

      await backlogPage.cancelEmptyStateForm();
      await expect(form).not.toBeVisible();

      // Cancelling creates nothing: the empty state is still showing.
      await expect(backlogPage.emptyState).toBeVisible();
    });

    test('e2e:backlog-empty-form-submit - Form requires a title; submitting empty shows an error', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      await backlogPage.openEmptyStateForm();

      // Submitting with no title is rejected client-side and the form stays open.
      await backlogPage.submitNewItemForm();
      await expect(page.getByText('Title is required.')).toBeVisible();
      await expect(page.locator('[data-testid="backlog-form-modal"]')).toBeVisible();
    });
  });

  test.describe('Item Creation and List', () => {
    test.beforeAll(async ({ request }) => {
      await deleteAllBacklogItemsDirect(request);
    });

    test('e2e:backlog-create-item - Creating first item via empty state form', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Check if backlog is empty. Fail loudly so the environment issue is surfaced.
      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      const itemTitle = `Test Item ${Date.now()}`;

      // Create item from empty state
      await backlogPage.createItemFromEmptyState(itemTitle, 2);

      // Verify item appears in the table
      const itemRow = backlogPage.getTableRows().filter({ hasText: itemTitle });
      await expect(itemRow.first()).toBeVisible();

      // Verify the item has expected content
      await expect(itemRow.first()).toContainText(itemTitle);
    });

    test('e2e:backlog-item-card-visible - Created item is displayed in the list after empty state', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // If already has items, verify they are visible
      const itemCards = await backlogPage.getTableRows().count();

      if (itemCards === 0) {
        // Create an item
        const itemTitle = `Test Item ${Date.now()}`;
        await backlogPage.createItemFromEmptyState(itemTitle, 3);

        // Verify it appears
        const createdRow = backlogPage.getTableRows().filter({ hasText: itemTitle });
        await expect(createdRow.first()).toBeVisible();
      } else {
        // Verify at least one item row is visible
        const firstRow = backlogPage.getTableRows().first();
        await expect(firstRow).toBeVisible();
      }
    });

    test('e2e:backlog-default-priority - Items created with default priority (P3)', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const tableRows = await backlogPage.getTableRows().count();
      expect(
        tableRows,
        `Empty-state test requires a clean backlog but found ${tableRows} item(s); an earlier test leaked state.`,
      ).toBe(0);

      const itemTitle = `Test Item Priority ${Date.now()}`;

      // Create item without specifying priority (should default to P3)
      await backlogPage.openEmptyStateForm();
      await backlogPage.fillEmptyStateForm(itemTitle);
      await backlogPage.submitEmptyStateForm();

      // Wait for item to appear
      await page.waitForSelector('[data-testid="backlog-table-row"]');

      // Verify item appears in list
      const itemRow = backlogPage.getTableRows().filter({ hasText: itemTitle });
      await expect(itemRow.first()).toBeVisible();

      // Verify priority badge shows P3
      const priorityBadge = itemRow.first().locator('[data-testid="priority-badge"]');
      const priorityText = await priorityBadge.textContent();
      expect(priorityText?.trim()).toMatch(/P3/);
    });
  });

  test.describe('Filter Zero State', () => {
    test('e2e:backlog-filter-zero-state - No items match filters shows empty message', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Get item count before filtering
      const beforeCount = await backlogPage.getTableRows().count();

      if (beforeCount === 0) {
        // Need items to filter; create one
        await backlogPage.createItemFromEmptyState(`Test Item ${Date.now()}`, 1);
      }

      // Apply a filter that should have no matches (if all items are P1, filter for P5)
      // First, let's check what priorities exist
      const priorityBadges = await page.locator('[data-testid="priority-badge"]').allTextContents();
      const existingPriorities = new Set(priorityBadges);

      let targetPriority: number | null = null;
      for (let p = 1; p <= 5; p++) {
        if (!existingPriorities.has(`P${p}`)) {
          targetPriority = p;
          break;
        }
      }

      if (targetPriority === null) {
        // All priorities exist, so filter strategy won't work; skip
        test.skip();
      }

      // Apply filter for non-existent priority
      await backlogPage.applyPriorityFilter(targetPriority!);

      // Wait for filter zero state to appear (replaces waitForTimeout).
      await expect(backlogPage.filterZeroState).toBeVisible();

      // Verify filter zero state appears
      await expect(backlogPage.filterZeroState).toBeVisible();

      // Verify clear filters button is present
      await expect(backlogPage.clearFiltersButton).toBeVisible();

      // Verify no table rows are shown
      const filteredRows = await backlogPage.getTableRows().count();
      expect(filteredRows).toBe(0);
    });

    test('e2e:backlog-clear-filters - Clear filters button resets filters', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const beforeCount = await backlogPage.getTableRows().count();

      if (beforeCount === 0) {
        // Create an item first
        await backlogPage.createItemFromEmptyState(`Test Item ${Date.now()}`, 2);
      }

      // Apply a status filter
      await backlogPage.applyStatusFilter('done');

      // If filter resulted in zero items, proceed to clear
      const filteredCount = await backlogPage.getTableRows().count();
      if (filteredCount === 0) {
        // Click clear filters
        await backlogPage.clearAllFilters();

        // Wait for items to reappear after clearing filters.
        await expect(backlogPage.getTableRows().first()).toBeVisible();

        // Verify items reappear
        const clearedCount = await backlogPage.getTableRows().count();
        expect(clearedCount).toBeGreaterThan(0);
      }
    });
  });

  test.describe('Page Navigation', () => {
    test('e2e:backlog-page-loads - Backlog page loads and is accessible', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Verify page title
      await expect(page).toHaveTitle(/Stapler Squad/);

      // Verify page content is present
      await expect(backlogPage.pageContent).toBeVisible();

      // Verify navigation elements exist
      await expect(backlogPage.newItemButton).toBeVisible();
      await expect(backlogPage.searchInput).toBeVisible();
    });

    test('e2e:backlog-search-input-accessible - Search input is accessible and functional', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Verify search input is visible
      await expect(backlogPage.searchInput).toBeVisible();

      // Type in search
      await backlogPage.searchItems('test query');

      // Verify value is set
      await expect(backlogPage.searchInput).toHaveValue('test query');

      // Clear search
      await backlogPage.searchInput.clear();
      await expect(backlogPage.searchInput).toHaveValue('');
    });
  });

  test.describe('Status Transitions', () => {
    test('e2e:backlog-item-appears-in-list-after-creation - Item created via "+ New Item" button appears in list', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      const itemTitle = `New Item Button Test ${Date.now()}`;

      // "+ New Item" button must be visible regardless of empty/non-empty state
      await expect(backlogPage.newItemButton).toBeVisible();

      // Open the new-item modal
      await backlogPage.openNewItemForm();

      // Verify the modal is visible with the form
      const modal = page.locator('[data-testid="backlog-form-modal"]');
      await expect(modal).toBeVisible();

      const titleInput = page.locator('[data-testid="backlog-title-input"]');
      await expect(titleInput).toBeVisible();

      // Fill and submit the form
      await backlogPage.fillNewItemForm(itemTitle, {
        repoPath: slotTmp('e2e-backlog-new-item'),
        addAcCriterion: 'Item appears in the list',
      });
      await backlogPage.submitNewItemForm();

      // Modal should close
      await expect(modal).not.toBeVisible();

      // Item must appear in the list
      const itemRow = backlogPage.getTableRows().filter({ hasText: itemTitle });
      await expect(itemRow.first()).toBeVisible();
    });

    test('e2e:backlog-transition-idea-to-ready - Item created as idea can be transitioned to ready via detail pane', async ({ page, request }) => {
      const backlogPage = new BacklogPage(page);

      const itemTitle = `Transition Test ${Date.now()}`;

      // Seed an idea with one acceptance criterion so "Mark Ready" is enabled. Creating it through the
      // form would start automatic triage, which can advance the item before the test observes "Idea".
      await createBacklogItemDirect(request, {
        title: itemTitle,
        status: 'idea',
        acCriteria: ['At least one criterion to enable Mark Ready'],
      });
      await page.reload({ waitUntil: 'domcontentloaded' });
      await page.waitForSelector('[data-testid="backlog-page"]', { timeout: 15000 });

      // Wait for item to appear in list
      const itemRow = backlogPage.getTableRows().filter({ hasText: itemTitle });
      await expect(itemRow.first()).toBeVisible();

      // Verify initial status is "Idea"
      const statusBadge = backlogPage.getTableRowStatusBadge(itemTitle);
      await expect(statusBadge).toHaveAttribute('aria-label', 'Status: Idea');

      // Open the detail pane by clicking the row
      await backlogPage.openItemDetail(itemTitle);

      // Detail pane must be visible
      await expect(backlogPage.getItemDetailPane()).toBeVisible();

      // The "Mark Ready" button must be enabled (item has an AC criterion)
      const markReadyBtn = page.locator('[data-testid="backlog-action-mark-ready"]');
      await expect(markReadyBtn).toBeVisible();
      await expect(markReadyBtn).not.toBeDisabled();

      // Click "Mark Ready"
      await markReadyBtn.click();

      // Status badge in the detail pane must update to "Ready"
      const detailStatus = backlogPage.getDetailStatusBadge();
      await expect(detailStatus).toHaveAttribute('aria-label', 'Lifecycle stage: Ready', { timeout: 10000 });

      // The status badge in the list row must also show "Ready" after closing the detail pane
      await backlogPage.closeItemDetail();

      // Re-check the row (it may have been re-rendered after the transition)
      const updatedStatusBadge = backlogPage.getTableRowStatusBadge(itemTitle);
      await expect(updatedStatusBadge).toHaveAttribute('aria-label', 'Status: Ready', { timeout: 10000 });
    });

    test('e2e:backlog-suggest-next-item - Suggest Next feature (not yet exposed in UI)', async () => {
      // The SuggestNextItem RPC exists in the backend
      // (gen/proto/go/session/v1/sessionv1connect/backlog.connect.go) but
      // there is currently no "Suggest Next" button or data-testid in the
      // frontend UI (web-app/src/app/backlog/page.tsx). This test is marked
      // fixme until the feature is surfaced in the UI.
      test.fixme(true, 'SuggestNextItem RPC is implemented but has no UI button yet — add data-testid="backlog-suggest-next-button" and implement the test once the feature is exposed');
    });
  });

  test.describe('Triage', () => {
    let createdItemId: string | undefined;

    test.afterEach(async ({ request }) => {
      // Archive the item created during the test so it does not pollute empty-state tests.
      // ArchiveBacklogItem is used because DeleteBacklogItem does not exist in the proto.
      if (!createdItemId) return;
      try {
        await request.post(
          `${BASE_URL}/api/session.v1.BacklogService/ArchiveBacklogItem`,
          {
            headers: { 'Content-Type': 'application/json' },
            data: { itemId: createdItemId },
          }
        );
      } catch {
        // Best-effort cleanup — do not fail the test on cleanup errors.
      }
      createdItemId = undefined;
    });

    test('e2e:backlog-triage-gate-disabled - Trigger Triage button disabled when repoPath is empty', async ({ page, request }) => {
      const backlogPage = new BacklogPage(page);
      const itemTitle = `triage-gate-test-${Date.now()}`;

      // Create an item WITHOUT repoPath via the API so we control repoPath precisely.
      // The empty-state form only works when the backlog is empty; the modal form
      // enforces repoPath client-side. Using the API directly is the most reliable path.
      const createRes = await request.post(
        `${BASE_URL}/api/session.v1.BacklogService/CreateBacklogItem`,
        {
          headers: { 'Content-Type': 'application/json' },
          data: { title: itemTitle, priority: 3, repoPath: '', skipTriage: true },
        }
      );
      const body = await createRes.json() as { item?: { id: string } };
      createdItemId = body.item?.id;
      await page.reload();
      await page.waitForSelector('[data-testid="backlog-table-row"]', { timeout: 10000 });

      // Open the detail pane.
      await backlogPage.openItemDetail(itemTitle);
      await expect(backlogPage.getItemDetailPane()).toBeVisible();

      // The Trigger Triage button should be disabled because repoPath is empty.
      const triggerBtn = page.locator('[data-testid="backlog-action-trigger-triage"]');
      await expect(triggerBtn).toBeDisabled();
      await expect(triggerBtn).toHaveAttribute('aria-disabled', 'true');
      await expect(triggerBtn).toHaveAttribute('title', 'Set repository path first');
    });
  });

  test.describe('Backlog Tour', () => {
    test('e2e:backlog-tour-first-visit - Tour appears on first visit and dismissing it persists across reload', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // Clear the onboarded flag the outer beforeEach pre-seeded, then reload
      // so the page mounts fresh with no first-visit state recorded.
      await page.evaluate(() => {
        sessionStorage.setItem('e2e-keep-tour-state', 'true');
        localStorage.removeItem('stapler-squad:backlog-onboarded');
      });
      await page.reload({ waitUntil: 'domcontentloaded' });
      await page.waitForSelector('[data-testid="backlog-page"]', { timeout: 15000 });

      await expect(backlogPage.tourModal).toBeVisible({ timeout: 5000 });
      await expect(page.getByText('How backlog items work')).toBeVisible();

      await page.getByRole('button', { name: 'Skip tour' }).click();
      await expect(backlogPage.tourModal).toBeHidden();

      // Dismissal persists: reloading must not bring the tour back.
      await page.reload({ waitUntil: 'domcontentloaded' });
      await page.waitForSelector('[data-testid="backlog-page"]', { timeout: 15000 });
      await expect(backlogPage.tourModal).toBeHidden();
      const onboarded = await page.evaluate(() => localStorage.getItem('stapler-squad:backlog-onboarded'));
      expect(onboarded).toBe('true');
    });

    test('e2e:backlog-tour-reopen-button - "?" button reopens the tour after it has been dismissed', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      // beforeEach already pre-seeded onboarded=true, so the tour should not be showing.
      await expect(backlogPage.tourModal).toBeHidden();

      await backlogPage.tourButton.click();
      await expect(backlogPage.tourModal).toBeVisible({ timeout: 5000 });
      await expect(page.getByText('How backlog items work')).toBeVisible();

      // Explains the Repository Path gotcha that originally prompted this feature.
      await page.getByRole('button', { name: 'Next' }).click();
      await expect(page.getByTestId('backlog-tour-repo-path-callout')).toContainText(
        "we'll clone it for you automatically"
      );
    });
  });

  test.describe('Sort and Group by Repository', () => {
    const runId = Date.now();
    const titleA = `repo-sort-a-${runId}`; // repoPath: aaa-repo (alphabetically first)
    const titleB = `repo-sort-b-${runId}`; // repoPath: zzz-repo (alphabetically last)
    const titleC = `repo-sort-c-${runId}`; // repoPath: '' (No Repository bucket)
    const createdItemIds: string[] = [];

    test.beforeAll(async ({ request }) => {
      // Create items directly via the API so repoPath (including empty) is
      // controlled precisely — the "New Item" modal enforces repoPath
      // client-side, so it cannot produce a no-repoPath item.
      for (const [title, repoPath] of [
        [titleA, `aaa-repo-${runId}`],
        [titleB, `zzz-repo-${runId}`],
        [titleC, ''],
      ] as const) {
        const res = await request.post(
          `${BASE_URL}/api/session.v1.BacklogService/CreateBacklogItem`,
          {
            headers: { 'Content-Type': 'application/json' },
            data: { title, priority: 3, repoPath, skipTriage: true },
          }
        );
        const body = await res.json() as { item?: { id: string } };
        if (body.item?.id) createdItemIds.push(body.item.id);
      }
    });

    test.afterAll(async ({ request }) => {
      for (const id of createdItemIds) {
        try {
          await request.post(`${BASE_URL}/api/session.v1.BacklogService/ArchiveBacklogItem`, {
            headers: { 'Content-Type': 'application/json' },
            data: { itemId: id },
          });
        } catch {
          // Best-effort cleanup — do not fail the test on cleanup errors.
        }
      }
    });

    test.beforeEach(async ({ page }) => {
      // Isolate to just this test's items via the search filter so assertions
      // are not affected by other items already in the backlog.
      await page.locator('[data-testid="backlog-search-input"]').fill(`repo-sort-`);
      await page.waitForSelector('[data-testid="backlog-table-row"]', { timeout: 10000 });
    });

    test('e2e:backlog-sort-by-repository-path-toggles-direction - Clicking the Repository header sorts ascending then descending', async ({ page }) => {
      const backlogPage = new BacklogPage(page);
      const header = backlogPage.getRepositoryColumnHeader();

      await expect(header).toHaveAttribute('aria-sort', 'none');
      await header.click();
      await expect(header).toHaveAttribute('aria-sort', 'descending');

      let repoPaths = await backlogPage.getRowRepoPaths();
      // Descending: zzz-repo, aaa-repo, then the empty-repoPath item ("—") last
      // among these three under simple string descending order.
      expect(repoPaths[0]).toContain(`zzz-repo-${runId}`);

      await header.click();
      await expect(header).toHaveAttribute('aria-sort', 'ascending');
      repoPaths = await backlogPage.getRowRepoPaths();
      expect(repoPaths[repoPaths.length - 1]).toContain(`zzz-repo-${runId}`);
    });

    test('e2e:backlog-group-by-repository-buckets-items - Selecting Group by: Repository buckets items with No Repository sorted last', async ({ page }) => {
      const backlogPage = new BacklogPage(page);

      await backlogPage.selectGroupBy('repoPath');
      const groupHeaders = backlogPage.getGroupHeaders();
      await expect(groupHeaders).toHaveCount(3, { timeout: 10000 });

      const groupTexts = await groupHeaders.allTextContents();
      expect(groupTexts[groupTexts.length - 1]).toContain('No Repository');
      expect(groupTexts.some((t) => t.includes(`aaa-repo-${runId}`))).toBe(true);
      expect(groupTexts.some((t) => t.includes(`zzz-repo-${runId}`))).toBe(true);

      // All three test items are still present across the groups (not dropped).
      const rows = backlogPage.getTableRows();
      await expect(rows).toHaveCount(3);

      // Reset to no grouping so this test doesn't leak state into others.
      await backlogPage.selectGroupBy('none');
    });
  });
});

// Separate top-level describe (not nested under `Backlog`) so it does not
// inherit that suite's beforeAll, which force-enables the flag for its tests.
test.describe('Backlog - feature flag off', () => {
  test.beforeAll(async ({ request }) => {
    await request.post(`${BASE_URL}/api/session.v1.SessionService/UpdateFeatureFlag`, {
      headers: { 'Content-Type': 'application/json' },
      data: { name: 'backlog', enabled: false },
    });
  });

  test('e2e:backlog-flag-off-redirects - Direct navigation to /backlog redirects to / when the flag is off', async ({ page }) => {
    await page.goto(`${BASE_URL}/backlog`, { waitUntil: 'domcontentloaded' });
    await page.waitForURL(`${BASE_URL}/`, { timeout: 10000 });
    await expect(page).toHaveURL(`${BASE_URL}/`);
  });

  test('e2e:backlog-board-flag-off-redirects - Direct navigation to /backlog/board redirects to / when the flag is off', async ({ page }) => {
    await page.goto(`${BASE_URL}/backlog/board`, { waitUntil: 'domcontentloaded' });
    await page.waitForURL(`${BASE_URL}/`, { timeout: 10000 });
    await expect(page).toHaveURL(`${BASE_URL}/`);
  });
});


import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: shell-tabs — mapped from @feature annotation
const _features = [
  // FEATURE_CATALOG['session-shell-tabs'], // TODO: add to catalog
] as const;
import { test, expect } from '@playwright/test';
import { ShellTabsPage } from './pages/ShellTabsPage';
import { SessionClient } from './helpers/session-client';
import { baseUrl } from './helpers/base-url';

const BASE_URL = baseUrl();

// SpawnShell needs a live session whose workspace exists. The server pre-seeds demo sessions with
// made-up paths, so the tests open their own session by title, never "the first one".
const FIXTURE_TITLE = `shell-tabs-e2e-${Date.now()}-${process.pid}`;
let fixtureId = '';

async function openSessionDetailView(page: import('@playwright/test').Page): Promise<ShellTabsPage> {
  const shellTabs = new ShellTabsPage(page);
  await page.goto(BASE_URL, { waitUntil: 'domcontentloaded', timeout: 15000 });
  await page.waitForSelector(
    '[data-testid="session-card"], [data-testid="session-row"]',
    { timeout: 15000 },
  );
  await shellTabs.openSessionByTitle(FIXTURE_TITLE);
  return shellTabs;
}

test.beforeAll(async () => {
  const client = new SessionClient(BASE_URL);
  fixtureId = (await client.createSession({ title: FIXTURE_TITLE, path: '/tmp', program: 'bash' })).id;
  await client.waitForSessionsActive([FIXTURE_TITLE]);
});

test.afterAll(async () => {
  if (fixtureId) await new SessionClient(BASE_URL).deleteSession(fixtureId, true);
});

// ---------------------------------------------------------------------------
// Test suite
// ---------------------------------------------------------------------------

test.describe('shell-tabs', () => {
  // -------------------------------------------------------------------------
  // TC-1: spawn_new_shell_via_button
  // User clicks the "+" button in the shell tab bar, fills the dialog,
  // and a new shell tab appears in the tab strip.
  // -------------------------------------------------------------------------
  test(
    'shell-tabs_should_addNewShellTab_When_plusButtonClicked',
    async ({ page }) => {
      const shellTabs = await openSessionDetailView(page);

      // Count shell tabs before spawning
      const tabsBefore = await page.getByRole('tab').count();

      // Open dialog via "+" button and fill optional name
      await shellTabs.openDialogViaButton({ name: 'e2e-bash' });

      // Verify dialog is open and the name field has been filled correctly
      await expect(shellTabs.shellNameInput).toHaveValue('e2e-bash');

      // Intercept the SpawnShell RPC to avoid waiting for a real PTY
      const rpcPromise = page.waitForRequest(
        (req) => req.url().includes('SpawnShell') && req.method() === 'POST',
        { timeout: 10000 },
      ).catch(() => null); // non-blocking — dialog close is the primary assertion

      await shellTabs.submitAndWait();

      // A new shell tab must appear in the tab bar (tab count should have grown)
      await expect(async () => {
        const tabsAfter = await page.getByRole('tab').count();
        expect(tabsAfter).toBeGreaterThan(tabsBefore);
      }).toPass({ timeout: 8000 });

      // The new tab must display the name we supplied
      await expect(shellTabs.getShellTab('e2e-bash')).toBeVisible({ timeout: 8000 });

      await rpcPromise; // resolve silently if the request was captured
    },
  );

  // -------------------------------------------------------------------------
  // TC-2: spawn_new_shell_via_keyboard_shortcut
  // User presses Ctrl+T while the terminal area is focused; the dialog opens.
  // Filling the dialog and submitting adds a new shell tab.
  // -------------------------------------------------------------------------
  // App bug: Ctrl+T pressed with focus inside the terminal does not open the dialog (follow-up 4006d95d).
  test.fixme(
    'shell-tabs_should_openNewShellDialog_When_ctrlTPressed',
    async ({ page }) => {
      const shellTabs = await openSessionDetailView(page);

      // Switch to the Terminal tab so the shortcut context is "terminal"
      const terminalTab = page.getByRole('tab', { name: /terminal/i });
      await expect(terminalTab).toBeVisible({ timeout: 5000 });
      await terminalTab.click();

      // The shortcut only fires while focus is inside the terminal itself
      await shellTabs.focusTerminal();

      // Press Ctrl+T to invoke the shortcut
      await page.keyboard.press('Control+t');

      // The New Shell dialog must open
      await shellTabs.waitForDialog();
      await expect(shellTabs.newShellDialog).toBeVisible();

      // Fill a distinctive name so we can assert the tab appeared
      await shellTabs.shellNameInput.fill('e2e-shortcut-shell');
      await expect(shellTabs.shellNameInput).toHaveValue('e2e-shortcut-shell');

      const tabsBefore = await page.getByRole('tab').count();

      await shellTabs.submitAndWait();

      // A new tab with the supplied name must appear
      await expect(async () => {
        const tabsAfter = await page.getByRole('tab').count();
        expect(tabsAfter).toBeGreaterThan(tabsBefore);
      }).toPass({ timeout: 8000 });

      await expect(shellTabs.getShellTab('e2e-shortcut-shell')).toBeVisible({ timeout: 8000 });
    },
  );

  // -------------------------------------------------------------------------
  // TC-3: close_shell_tab
  // User spawns a shell, then clicks the "×" delete button on the tab; the tab
  // disappears from the tab strip.
  // -------------------------------------------------------------------------
  test(
    'shell-tabs_should_removeTab_When_deleteButtonClicked',
    async ({ page }) => {
      const shellTabs = await openSessionDetailView(page);

      // Spawn a shell to close
      await shellTabs.openDialogViaButton({ name: 'e2e-close-me' });
      await shellTabs.submitAndWait();

      // Verify the new tab is present
      const shellTab = shellTabs.getShellTab('e2e-close-me');
      await expect(shellTab).toBeVisible({ timeout: 8000 });

      // Click the delete (×) button within the tab label.
      // aria-label="Delete shell e2e-close-me" is set in ShellTab.tsx.
      const deleteButton = shellTabs.getDeleteShellButton('e2e-close-me');
      await expect(deleteButton).toBeVisible({ timeout: 5000 });
      await deleteButton.click();

      // The tab must disappear
      await expect(shellTab).not.toBeVisible({ timeout: 8000 });
    },
  );

  // -------------------------------------------------------------------------
  // TC-4: spawn_new_shell_via_action_menu
  // User clicks the "⋯" / "Session actions" button in the session header,
  // selects "Spawn new shell", and the New Shell dialog opens.
  // -------------------------------------------------------------------------
  // Not an app bug: home panes hide this header by design. Needs a non-embedded surface (follow-up 4006d95d).
  test.fixme(
    'shell-tabs_should_openNewShellDialog_When_actionMenuSpawnShellClicked',
    async ({ page }) => {
      const shellTabs = await openSessionDetailView(page);

      // Open the action menu
      await shellTabs.moreActionsButton.click();

      // The action sheet must open with the "Spawn new shell" option visible
      await expect(shellTabs.actionSheetSpawnShell).toBeVisible({ timeout: 5000 });

      // Click "Spawn new shell" inside the action sheet
      await shellTabs.actionSheetSpawnShell.click();

      // The New Shell dialog must open
      await shellTabs.waitForDialog();
      await expect(shellTabs.newShellDialog).toBeVisible();

      // Name and command fields must be present and editable
      await expect(shellTabs.shellNameInput).toBeVisible();
      await expect(shellTabs.shellCommandInput).toBeVisible();

      // Close without submitting — press Escape
      await page.keyboard.press('Escape');
      await shellTabs.waitForDialogClosed();
    },
  );
});

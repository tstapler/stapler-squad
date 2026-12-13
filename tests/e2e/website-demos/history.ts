// @feature website-demos
// Shared by the history card shots and the pick-up-where-you-left-off tour.
import { expect, test, type Page } from '@playwright/test';

export const HISTORY_TITLE = 'h1:has-text("History")';
/** The server reads ~/.claude history at start-up and keeps that reading this long. */
const HISTORY_CACHE_MS = 5 * 60_000;

/** Reloads /history until the seeded conversations are listed. */
export async function waitForHistory(page: Page): Promise<void> {
  test.setTimeout(test.info().timeout + HISTORY_CACHE_MS + 60_000);
  await expect(async () => {
    await page.reload();
    await expect(page.getByText(/History \([1-9]\d* of/)).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: HISTORY_CACHE_MS + 30_000, intervals: [15_000] });
}

export async function openEntry(page: Page, title: string): Promise<void> {
  await page.getByText(title).first().click();
  await expect(page.getByText('Entry Details')).toBeVisible();
}

export const resumeDialog = (page: Page) => page.getByText('This will start a new session continuing the conversation with Claude.');

/** Opens the Resume confirmation for the selected entry; nothing starts until it is confirmed. */
export async function openResume(page: Page): Promise<void> {
  await page.getByRole('button', { name: /Resume/ }).first().click();
  await expect(resumeDialog(page)).toBeVisible();
}

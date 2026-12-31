import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
const _features = [FEATURE_CATALOG['session-list'], FEATURE_CATALOG['review-queue-list']] as const;
import { test, expect } from '@playwright/test';
import { baseUrl } from './helpers/base-url';

// Base URL falls back to the production server port; playwright.config.ts sets baseURL
const BASE_URL = baseUrl();

test.describe('Smoke Tests', () => {
  test('review queue page loads successfully', async ({ page }) => {
    // Navigate and wait for DOM content (WebSocket keeps network busy, so don't wait for networkidle)
    await page.goto(`${BASE_URL}/review-queue`, {
      waitUntil: 'domcontentloaded',
      timeout: 10000
    });

    // Check page title
    await expect(page).toHaveTitle(/Stapler Squad/);

    // Check that review queue component is present with longer timeout for hydration
    await expect(page.locator('[data-testid="review-queue"]')).toBeVisible({ timeout: 10000 });

    // Verify panel title is present using role-based locator (more specific than text match)
    await expect(page.getByRole('heading', { name: 'Review Queue' })).toBeVisible();
    await expect(page.getByTestId('review-queue-loaded')).toBeAttached({ timeout: 10000 });

    console.log('✅ Review queue page loaded successfully');
  });

  test('home page loads successfully', async ({ page }) => {
    await page.goto(BASE_URL);

    await expect(page).toHaveTitle(/Stapler Squad/);

    console.log('✅ Home page loaded successfully');
  });

  test('navigation header is present', async ({ page }) => {
    await page.goto(BASE_URL);

    // Check for navigation links
    await expect(page.getByRole('link', { name: 'Sessions', exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: /^Review Queue/ }).first()).toBeVisible();
    await expect(page.getByRole('button', { name: /new session/i }).first()).toBeVisible();

    console.log('✅ Navigation header is present');
  });
});

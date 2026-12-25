import { FEATURE_CATALOG } from '../../../web-app/src/lib/features';
const _features = [FEATURE_CATALOG['terminal-render']] as const;
import { test, expect } from '@playwright/test';
import {
  setupStressTestPage,
  selectPreset,
  startTest,
  stopTest,
  waitForTestCompletion,
  getMetrics,
  getLinesProcessed,
  assertFrameRate,
} from './helpers';

// Frame counts and frame times follow the runner's requestAnimationFrame rate, so CI asserts that every
// scheduled line was parsed and that no single stall froze the page. Frame-time floors run off CI (issue #1182).
const FREEZE_LIMIT_MS = 5000;

test.describe('Log Flood Tests', () => {
  test.beforeEach(async ({ page }) => {
    await setupStressTestPage(page);
  });

  test('should handle 1K lines/sec log flood', async ({ page }) => {
    await selectPreset(page, 'LOG_1K');
    await startTest(page);
    await waitForTestCompletion(page, 15000);

    const metrics = await getMetrics(page);
    console.log('Log flood 1K metrics:', metrics);

    expect(metrics.linesProcessed).toBe(5 * 1000);
    expect(metrics.maxFrameTime).toBeLessThan(FREEZE_LIMIT_MS);
    if (!process.env.CI) {
      assertFrameRate(metrics, 30, 1.0); // More lenient for log flood
    }
  });

  test('should handle 5K lines/sec log flood', async ({ page }) => {
    await selectPreset(page, 'LOG_5K');
    await startTest(page);
    await waitForTestCompletion(page, 15000);

    const metrics = await getMetrics(page);
    console.log('Log flood 5K metrics:', metrics);

    expect(metrics.linesProcessed).toBe(5 * 5000);
    expect(metrics.maxFrameTime).toBeLessThan(FREEZE_LIMIT_MS);
    if (!process.env.CI) {
      expect(metrics.avgFrameTime).toBeLessThan(100);
    }
  });

  test('should handle 10K lines/sec log flood', async ({ page }) => {
    await selectPreset(page, 'LOG_10K');
    await startTest(page);
    await waitForTestCompletion(page, 15000);

    const metrics = await getMetrics(page);
    console.log('Log flood 10K metrics:', metrics);

    expect(metrics.linesProcessed).toBe(3 * 10000);
    expect(metrics.maxFrameTime).toBeLessThan(FREEZE_LIMIT_MS);
    if (!process.env.CI) {
      expect(metrics.maxFrameTime).toBeLessThan(500);
    }
  });

  test('should maintain scrollback integrity during log flood', async ({ page }) => {
    await selectPreset(page, 'LOG_1K');
    await startTest(page);

    // Let some logs accumulate
    await expect.poll(() => getLinesProcessed(page), { timeout: 10000 }).toBeGreaterThan(500);

    await stopTest(page);

    // Terminal should have content (verify via screenshot size)
    const screenshot = await page.getByTestId('terminal-container').screenshot();
    expect(screenshot.length).toBeGreaterThan(5000);
  });

  test('should not freeze browser during sustained log flood', async ({ page }) => {
    await selectPreset(page, 'LOG_5K');
    await startTest(page);

    // The page answers and the terminal keeps parsing: the count advances on successive reads.
    let previous = 0;
    for (let i = 0; i < 3; i++) {
      await expect.poll(() => getLinesProcessed(page)).toBeGreaterThan(previous);
      previous = await getLinesProcessed(page);
    }

    await stopTest(page);
  });

  test('should handle colored log output correctly', async ({ page }) => {
    // LOG presets include colors by default
    await selectPreset(page, 'LOG_1K');
    await startTest(page);

    await expect.poll(() => getLinesProcessed(page), { timeout: 10000 }).toBeGreaterThan(500);

    // Take screenshot to verify colors are rendering
    const screenshot = await page.getByTestId('terminal-container').screenshot();

    await stopTest(page);

    // Screenshot with colors should be larger than plain text
    expect(screenshot.length).toBeGreaterThan(10000);
  });

  test('should complete all scheduled log batches', async ({ page }) => {
    await selectPreset(page, 'LOG_1K');

    const startTime = Date.now();
    await startTest(page);
    await waitForTestCompletion(page, 15000);

    // The upper bound is the completion timeout; a tighter one would measure runner speed.
    expect(Date.now() - startTime).toBeGreaterThan(4000);
    expect(await getLinesProcessed(page)).toBe(5 * 1000);
  });
});

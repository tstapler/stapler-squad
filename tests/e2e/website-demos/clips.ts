// @feature website-demos
// Legacy, non-tour demo clips. Tours live one per file in tours/<id>.ts and are found by
// glob (scene.ts discoverScenes); this list only holds clips no tour owns yet. `name` is
// the file name (<name>.webm), mapped to a feature card in website/scripts/build-features.mjs
// (DEMO_CLIP_BY_HEADING); `title` is the title-card text.
import { expect } from '@playwright/test';
import { GROUP_BY, SEARCH, closeFilters, openFilters, showDiffColumn, widenList } from './dashboard';
import { caption, typeSlowly, type ClipSpec } from './recorder';
import { RULE_NAME, RULE_PATTERN, RULE_TOOL, DEMO_RULE } from './rules';
import { hold } from './hold';

export type Clip = ClipSpec;

export const CLIPS: Clip[] = [
  {
    name: 'session-dashboard',
    title: 'Every agent, one dashboard',
    scenes: async (page, clip) => {
      await page.goto('/');
      await widenList(page);
      await showDiffColumn(page);
      await clip.ready();
      await page.mouse.move(1240, 700); // park the pointer off the content
      await hold(page, 800);
      await caption(page, 'Every agent in one list, with its changes');

      await typeSlowly(page, SEARCH, 'payment');
      await hold(page, 700);
      await caption(page, 'Search narrows the list as you type');
      await page.locator(SEARCH).first().clear();

      await openFilters(page);
      await page.locator(GROUP_BY).selectOption('tag');
      await expect(page.locator(GROUP_BY)).toHaveValue('tag');
      await closeFilters(page);
      await expect(page.locator('button[aria-label="Collapse API category"]')).toBeVisible();
      await caption(page, 'Regroup by tag, branch, path, or status');
      await hold(page, 600);
    },
  },
  {
    name: 'auto-approval-rules',
    title: 'Automate the predictable',
    scenes: async (page, clip) => {
      await page.goto('/rules');
      await page.getByText('Approval Rules').first().waitFor({ timeout: 30_000 });
      await clip.ready();
      await hold(page, 600);
      await page.getByRole('button', { name: /^Built-in/ }).click();
      await hold(page, 600);
      await caption(page, 'Built-in rules cover the routine commands');

      await page.getByRole('button', { name: /^All/ }).first().click();
      await page.getByRole('button', { name: /add custom rule/i }).first().click();
      await page.locator(RULE_NAME).first().waitFor();
      // data-testid locators, not placeholders: the form has been redesigned once already.
      await typeSlowly(page, RULE_NAME, DEMO_RULE.name, 60);
      await typeSlowly(page, RULE_TOOL, DEMO_RULE.tool, 90);
      await typeSlowly(page, RULE_PATTERN, DEMO_RULE.pattern, 60);
      await expect(page.locator(RULE_PATTERN).first()).toHaveValue(DEMO_RULE.pattern);
      await caption(page, 'Add your own pattern for what is always safe');
      await page.getByRole('dialog').getByRole('button', { name: /cancel/i }).click(); // never persist demo input
      await hold(page, 500);
    },
  },
];

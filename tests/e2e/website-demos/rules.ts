// @feature website-demos
import { expect, type Page } from '@playwright/test';
import { onScreen, PROOF_TIMEOUT } from './proofs';

export const RULE_NAME = '[data-testid="form-name-input"]';
export const RULE_TOOL = '[data-testid="form-tool-name-input"]';
export const RULE_PATTERN = '[data-testid="form-command-pattern-input"]';
export const CUSTOM_TAB = /^Custom \(\d+\)$/;
// Built-in "Escalate chmod/chown" asks about this; a saved allow rule overrides it (checked on a
// running server). An unknown program name stays escalated: the domain check ignores allow rules.
export const DEMO_RULE = { name: 'Allow chmod on build scripts', tool: 'Bash', pattern: '^chmod \\+x scripts/' } as const;

/**
 * Opens the approval-rule builder for a new rule. Above 640px the page has no "add" control while
 * rules exist (the FAB is mobile-only), so a search with no hits surfaces the empty-state button.
 */
export async function openNewRuleBuilder(page: Page): Promise<void> {
  const search = page.locator('input[aria-label="Search rules"]');
  await search.fill('no such rule');
  await page.locator('[data-testid="add-rule-button"]').click();
  await search.clear();
  await page.locator(RULE_NAME).first().waitFor();
}

/** The builder filled in with DEMO_RULE; nothing is saved. */
export async function fillDemoRule(page: Page): Promise<void> {
  await openNewRuleBuilder(page);
  await page.locator(RULE_NAME).first().fill(DEMO_RULE.name);
  await page.locator(RULE_TOOL).first().fill(DEMO_RULE.tool);
  await page.locator(RULE_PATTERN).first().fill(DEMO_RULE.pattern);
  await page.getByRole('dialog').getByRole('button', { name: /auto-allow/i }).first().click();
  await toolFieldToTop(page);
}

// Tool, pattern, decision and name only fit together with the tool field at the top.
async function toolFieldToTop(page: Page): Promise<void> {
  await page.locator(RULE_TOOL).first().evaluate((el) => el.scrollIntoView({ block: 'start' }));
}

export async function provesDemoRule(page: Page): Promise<void> {
  await expect(page.locator(RULE_PATTERN).first()).toHaveValue(DEMO_RULE.pattern);
  // Content that loads after the first scroll can move the form, so scroll again until it holds.
  await expect(async () => {
    await toolFieldToTop(page);
    await expect(page.locator(RULE_NAME).first(), 'rule name field').toBeInViewport({ timeout: 1_000 });
  }).toPass({ timeout: PROOF_TIMEOUT });
  await onScreen(page.locator(RULE_PATTERN), 'rule pattern field');
}

/** The user's own rules, with the table at the top of the window. */
export async function showCustomRules(page: Page): Promise<void> {
  await page.getByRole('button', { name: CUSTOM_TAB }).click();
  await page.getByRole('heading', { name: 'Approval Rules' }).first().evaluate((el) => el.scrollIntoView({ block: 'start' }));
}

// @feature website-demos
// Tour 2: an agent waits for approval, you decide in the Review Queue, then teach the rules
// so it never asks again, and check the Approval Analytics. Needs the `default` and
// `approvals` scenarios (the `checkout-release` session, seeded rules and hook traffic). The
// custom rule form is cancelled, so nothing is persisted.
import { expect, type Page } from '@playwright/test';
import { GATE_APPROVE, GATE_DENY, showApproval } from '../approval';
import { caption } from '../recorder';
import { hold } from '../hold';
import { onScreen, seen, visible } from '../proofs';
import { RULE_NAME, fillDemoRule, provesDemoRule, showCustomRules } from '../rules';
import type { Scene } from '../scene';

const QUEUE = '[data-testid="review-queue"]';
const RULES_TABLE = 'table';
const ADD_RULE = 'button:has-text("Add Custom Rule")';
const ANALYTICS_HEADING = 'h2:has-text("Approval Analytics")';
const ANALYTICS_WINDOW = '[role="group"][aria-label="Time window"]';

const showAnalytics = (page: Page) => page.locator(ANALYTICS_HEADING).first().evaluate((el) => el.scrollIntoView({ block: 'start' }));

export const scene: Scene = {
  name: 'approval-review',
  title: 'Approve once, automate the rest',
  landing: { path: '/review-queue', landmark: QUEUE },
  quotes: ['Approval Analytics'],
  scenes: async (page, clip) => {
    await page.goto('/review-queue');
    await showApproval(page);
    await clip.ready();
    await page.mouse.move(1240, 700);
    await hold(page, 800);
    await caption(page, 'Agents that need a decision wait in the Review Queue');

    await page.goto('/rules');
    await showCustomRules(page);
    await expect(page.getByText('Ask before git push').first()).toBeVisible();
    await caption(page, 'Rules decide the routine commands for you');

    await fillDemoRule(page);
    await caption(page, 'Add a custom rule for what is always safe');
    await page.getByRole('dialog').getByRole('button', { name: /cancel/i }).click(); // never persist demo input

    await showAnalytics(page);
    await caption(page, 'Approval Analytics shows what your rules decided');
    await hold(page, 600);
  },
  shots: [
    {
      name: 'approval-review-1',
      route: '/review-queue',
      landmark: QUEUE,
      prepare: showApproval,
      proves: visible(GATE_APPROVE, GATE_DENY),
      annotations: [{ selector: GATE_APPROVE, n: 1 }],
    },
    {
      name: 'approval-review-2',
      route: '/rules',
      landmark: RULES_TABLE,
      prepare: showCustomRules,
      proves: seen('Ask before git push', 'Allow go test'),
      annotations: [
        { selector: RULES_TABLE, n: 1 },
        { selector: ADD_RULE, n: 2 },
      ],
    },
    {
      name: 'approval-review-3',
      route: '/rules',
      landmark: RULES_TABLE,
      prepare: fillDemoRule,
      proves: provesDemoRule,
      annotations: [{ selector: RULE_NAME, n: 1 }],
    },
    {
      name: 'approval-review-4',
      route: '/rules',
      landmark: ANALYTICS_HEADING,
      prepare: showAnalytics,
      proves: async (page) => {
        const total = page.getByText('Total decisions').first();
        await onScreen(total, 'analytics total');
        await expect(total.locator('..')).toContainText(/[1-9]\d*/);
      },
      annotations: [{ selector: ANALYTICS_WINDOW, n: 1 }],
    },
  ],
};

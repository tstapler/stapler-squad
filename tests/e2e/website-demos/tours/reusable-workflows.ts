// @feature website-demos
// Seeded by the `reusable` scenario: two saved workflows that start canned agents, one run
// with an input ("Topic Synthesis") and one on a nightly schedule.
import { expect, test, type Page } from '@playwright/test';
import { hold } from '../hold';
import { onScreen, seen } from '../proofs';
import { caption } from '../recorder';
import type { Scene } from '../scene';
import { agentAnswered, closeOmnibar, createdSessionId, deleteSessions, openOmnibar, showSessionTerminal } from '../sessions';

const TITLE = 'h1:has-text("Workflows")';
const TOPIC = 'how SQLite write-ahead logging works';
const RUN_DIALOG = '[data-testid="workflow-run-overlay"]';
const CHIP = '[data-testid="workflow-resolution-chip"]';
const ANSWER = /Pages created or changed/;

const cleanup = (baseURL: string) => deleteSessions(baseURL, /^Topic Synthesis /);
const row = (page: Page, slug: string) => page.getByRole('row').filter({ hasText: `@${slug}` });
const templateField = (page: Page) => page.getByPlaceholder(/template wrapping the user-supplied/);
const schedule = (page: Page) => page.getByText('Enable scheduled runs');

/** The table needs the width the sidebar takes. */
async function openWorkflows(page: Page): Promise<void> {
  await page.locator(TITLE).waitFor();
  const collapse = page.getByTitle('Collapse navigation');
  if (await collapse.isVisible()) await collapse.click();
  await row(page, 'topic-synthesis').waitFor();
}

async function editWorkflow(page: Page, slug: string): Promise<void> {
  await row(page, slug).getByRole('button', { name: /Edit/ }).click();
}

async function showTemplate(page: Page): Promise<void> {
  await editWorkflow(page, 'topic-synthesis');
  await expect(templateField(page)).toHaveValue(/\{\{input\}\}/);
  await page.getByText('Input Template', { exact: true }).scrollIntoViewIfNeeded();
}

async function fillRunDialog(page: Page, delay = 0): Promise<void> {
  await row(page, 'topic-synthesis').getByRole('button', { name: /Run/ }).click();
  await page.locator(RUN_DIALOG).locator('textarea, input[type="text"]').first().pressSequentially(TOPIC, { delay });
}

async function submitRun(page: Page): Promise<string> {
  await page.locator(RUN_DIALOG).getByRole('button', { name: /^(▶ )?run/i }).click();
  return createdSessionId(page);
}

async function typeInvocation(page: Page, delay = 0): Promise<void> {
  await (await openOmnibar(page)).pressSequentially(`@topic-synthesis ${TOPIC}`, { delay });
  await expect(page.locator(CHIP)).toContainText(TOPIC);
}

async function showSchedule(page: Page): Promise<void> {
  await editWorkflow(page, 'nightly-worktree-cleanup');
  await schedule(page).scrollIntoViewIfNeeded();
  await page.getByText('Keep Sessions', { exact: true }).scrollIntoViewIfNeeded();
}

const proveSchedule = async (page: Page) => {
  await onScreen(schedule(page), 'schedule switch');
  await expect(page.getByRole('checkbox', { name: 'Enable scheduled runs' })).toBeChecked();
  await expect(page.getByLabel('Frequency')).toHaveValue('daily');
  await expect(page.getByLabel('Time', { exact: true })).toHaveValue('03:00');
};

export const scene: Scene = {
  name: 'reusable-workflows',
  title: 'Save a prompt, run it again',
  landing: { path: '/workflows', landmark: TITLE },
  seeded: 'rpc',
  scenes: async (page, clip) => {
    test.setTimeout(test.info().timeout * 2);
    await page.goto('/workflows');
    await openWorkflows(page);
    await clip.ready();

    await showTemplate(page);
    await caption(page, 'The input template marks where your topic goes');
    await page.getByRole('button', { name: /^cancel$/i }).click();

    await fillRunDialog(page, 30);
    await caption(page, 'Run it from the page and type a topic');
    const id = await submitRun(page);
    await caption(page, 'A new session starts in the wiki directory');

    await page.goto('/workflows');
    await openWorkflows(page);
    await typeInvocation(page, 25);
    await caption(page, 'Or type @topic-synthesis and the topic in the omnibar');
    await closeOmnibar(page);

    await showSchedule(page);
    await caption(page, 'This one runs every day at 03:00, with no auto-approve');
    await page.getByRole('button', { name: /^cancel$/i }).click();

    await agentAnswered(page, id, ANSWER);
    await showSessionTerminal(page, id);
    await caption(page, 'Back to the first run: the pages it wrote');
    await hold(page, 800);
  },
  cleanup,
  shots: [
    {
      name: 'reusable-workflows-1', route: '/workflows',
      landmark: TITLE,
      prepare: async (page) => {
        await openWorkflows(page);
        await showTemplate(page);
      },
      proves: async (page) => {
        await onScreen(templateField(page), 'input template');
        await expect(templateField(page)).toHaveValue(/^Topic: \{\{input\}\}/);
      },
      annotations: [{ selector: 'textarea[placeholder*="template wrapping"]', n: 1 }],
    },
    {
      name: 'reusable-workflows-2', route: '/workflows',
      landmark: TITLE,
      prepare: async (page) => {
        await openWorkflows(page);
        await fillRunDialog(page);
      },
      proves: seen('Run Topic Synthesis'),
      annotations: [{ selector: `${RUN_DIALOG} textarea, ${RUN_DIALOG} input[type="text"]`, n: 1 }],
    },
    {
      name: 'reusable-workflows-3', route: '/workflows',
      landmark: TITLE,
      prepare: async (page) => {
        await openWorkflows(page);
        await fillRunDialog(page);
        const id = await submitRun(page);
        await agentAnswered(page, id, ANSWER);
        await showSessionTerminal(page, id);
      },
      proves: seen('Connected', /^Topic Synthesis /),
      cleanup,
    },
    {
      name: 'reusable-workflows-4', route: '/workflows',
      landmark: TITLE,
      prepare: async (page) => {
        await openWorkflows(page);
        await typeInvocation(page);
      },
      proves: async (page) => {
        await expect(page.locator(CHIP)).toContainText('Workflow: @topic-synthesis (Topic Synthesis)');
        await onScreen(page.locator(CHIP), 'workflow chip');
      },
      annotations: [{ selector: CHIP, n: 1 }],
    },
    {
      name: 'reusable-workflows-5', route: '/workflows',
      landmark: TITLE,
      prepare: async (page) => {
        await openWorkflows(page);
        await showSchedule(page);
      },
      proves: proveSchedule,
      annotations: [{ selector: 'role=combobox[name="Frequency"]', n: 1 }],
    },
  ],
};

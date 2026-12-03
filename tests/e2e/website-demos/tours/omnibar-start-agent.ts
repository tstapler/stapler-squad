// @feature website-demos
// Seeded by the `omnibar` scenario: grouped aliases, their directories under the server's
// HOME, two user slash commands and a canned "Demo agent" program.
import { expect, test, type Page } from '@playwright/test';
import { ROW } from '../dashboard';
import { hold } from '../hold';
import { all, inDialog, onScreen, seen } from '../proofs';
import { caption } from '../recorder';
import type { Scene } from '../scene';
import { OMNIBAR_INPUT, agentAnswered, closeOmnibar, createdSessionId, deleteSessions, openOmnibar, showSessionTerminal } from '../sessions';

const SESSION = 'fix-checkout';
const CHIP = '[data-testid="alias-resolution-chip"]';
const NAME = 'role=textbox[name=/^Session Name/]';
const PROGRAM = '#omnibar-program';
const SLASH = '#omnibar-first-prompt-slash-listbox';
const CREATE = '[data-testid="omnibar-create-session-button"]';
const ANSWER = /I read the project notes/;

const cleanup = (baseURL: string) => deleteSessions(baseURL, new RegExp(`^${SESSION}$`));
const prompt = (page: Page) => page.getByPlaceholder(/Type \/ for slash commands/);

async function browseAliases(page: Page, delay = 0): Promise<void> {
  await (await openOmnibar(page)).pressSequentially('@', { delay });
}

async function completeAlias(page: Page, delay = 0): Promise<void> {
  const input = await openOmnibar(page);
  await input.pressSequentially('@sh', { delay });
  await input.press('Tab'); // completes to "@shop "
  await input.pressSequentially(`${SESSION} --model sonnet`, { delay });
  await expect(page.locator(NAME)).toHaveValue(SESSION);
}

async function completePath(page: Page, delay = 0): Promise<void> {
  const input = page.locator(OMNIBAR_INPUT);
  await input.fill('');
  await input.pressSequentially('~/shop/', { delay });
}

async function suggestSlashCommand(page: Page, delay = 0): Promise<void> {
  await page.getByText('Advanced Options').click();
  await prompt(page).click();
  await prompt(page).pressSequentially('/sh', { delay });
  await expect(page.locator(SLASH)).toBeVisible();
  await page.locator(PROGRAM).scrollIntoViewIfNeeded();
}

/** Clicked, because Tab on a suggestion also moves the session type on (a product bug). */
async function finishPrompt(page: Page, delay = 0): Promise<void> {
  await page.getByRole('option', { name: /ship-check/ }).click();
  await expect(prompt(page)).toHaveValue('/ship-check ');
  await prompt(page).pressSequentially('before the fix ships', { delay });
}

async function create(page: Page): Promise<string> {
  await page.locator(CREATE).click();
  return createdSessionId(page);
}

const hydrated = (page: Page) => page.locator(ROW).first().waitFor();

export const scene: Scene = {
  name: 'omnibar-start-agent',
  title: 'Start an agent from the omnibar',
  landing: { path: '/', landmark: ROW },
  seeded: 'rpc',
  scenes: async (page, clip) => {
    test.setTimeout(test.info().timeout * 2);
    await page.goto('/');
    await hydrated(page);
    await clip.ready();

    await browseAliases(page, 80);
    await caption(page, 'Type @ to browse your aliases by group');
    await closeOmnibar(page);

    await openOmnibar(page);
    await completePath(page, 60);
    await caption(page, 'Or type a path and see matching directories');
    await closeOmnibar(page);

    await completeAlias(page, 50);
    await caption(page, 'Tab completes the alias; add a name and a flag');
    await suggestSlashCommand(page, 80);
    await caption(page, 'Pick the program, and type / to find a command');
    await finishPrompt(page, 20);
    await hold(page, 600);
    const id = await create(page);
    await caption(page, 'The session starts and receives your first prompt');
    await agentAnswered(page, id, ANSWER);
    await showSessionTerminal(page, id);
    await caption(page, 'The agent is working on it');
    await hold(page, 800);
  },
  cleanup,
  shots: [
    {
      name: 'omnibar-start-agent-1', route: '/',
      landmark: ROW,
      prepare: async (page) => {
        await hydrated(page);
        await browseAliases(page);
      },
      proves: inDialog('@shop-web', '@infra', '@topic-synthesis'),
      annotations: [{ selector: OMNIBAR_INPUT, n: 1 }],
    },
    {
      name: 'omnibar-start-agent-2', route: '/',
      landmark: ROW,
      prepare: async (page) => {
        await hydrated(page);
        await completeAlias(page);
      },
      proves: async (page) => {
        await expect(page.locator(CHIP)).toContainText(`Alias resolved: @shop · ${SESSION} · --model sonnet (appended)`);
        await expect(page.locator(NAME)).toHaveValue(SESSION);
      },
      annotations: [
        { selector: CHIP, n: 1 },
        { selector: NAME, n: 2 },
      ],
    },
    {
      name: 'omnibar-start-agent-3', route: '/',
      landmark: ROW,
      prepare: async (page) => {
        await hydrated(page);
        await openOmnibar(page);
        await completePath(page);
      },
      proves: inDialog('checkout-service', 'infra-modules', 'search-service'),
      annotations: [{ selector: OMNIBAR_INPUT, n: 1 }],
    },
    {
      name: 'omnibar-start-agent-4', route: '/',
      landmark: ROW,
      prepare: async (page) => {
        await hydrated(page);
        await completeAlias(page);
        await suggestSlashCommand(page);
      },
      proves: async (page) => {
        await expect(page.locator(PROGRAM)).toHaveValue('demo-agent');
        await onScreen(page.locator(PROGRAM), 'program list');
        await onScreen(page.getByRole('option', { name: /ship-check/ }), 'slash suggestion');
      },
      annotations: [
        { selector: SLASH, n: 1 },
        { selector: PROGRAM, n: 2 },
      ],
    },
    {
      name: 'omnibar-start-agent-5', route: '/',
      landmark: ROW,
      prepare: async (page) => {
        await hydrated(page);
        await completeAlias(page);
        await suggestSlashCommand(page);
        await finishPrompt(page);
        const id = await create(page);
        await agentAnswered(page, id, ANSWER);
        await showSessionTerminal(page, id);
      },
      proves: all(seen('Connected', SESSION)),
      cleanup,
    },
  ],
};

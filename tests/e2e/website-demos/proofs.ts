// @feature website-demos
// What a still must show before it is captured.
import { expect, type Locator, type Page } from '@playwright/test';

export const PROOF_TIMEOUT = 20_000;

export type Proof = (page: Page) => Promise<void>;

/** The locator's first match is visible and inside the viewport, so the still contains it. */
export async function onScreen(target: Locator, what: string): Promise<void> {
  await expect(target.first(), what).toBeInViewport({ timeout: PROOF_TIMEOUT });
}

/** Every text (string or pattern) is on screen. */
export function seen(...texts: (string | RegExp)[]): Proof {
  return async (page) => {
    for (const t of texts) await onScreen(page.getByText(t).filter({ visible: true }), String(t));
  };
}

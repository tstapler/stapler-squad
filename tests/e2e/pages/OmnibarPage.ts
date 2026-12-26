import { expect, type Locator, type Page } from '@playwright/test';
import { baseUrl } from '../helpers/base-url';

/** Session-type radio labels, as rendered by SessionTypeRadioGroup in OmnibarCreationPanel.tsx. */
export const SESSION_TYPE_LABELS = {
  new_worktree: 'New branch (isolated)',
  directory: 'Existing folder',
  existing_worktree: 'Existing branch',
  one_off: 'Temporary (no git)',
  new_project: 'New Project',
} as const;

export type SessionType = keyof typeof SESSION_TYPE_LABELS;

/** Hidden behind the "More" toggle until expanded. */
const ADVANCED_TYPES: ReadonlySet<SessionType> = new Set(['existing_worktree', 'new_project']);

/** The omnibar's creation panel. */
export class OmnibarPage {
  readonly input: Locator;
  readonly sessionName: Locator;
  readonly typeGroup: Locator;
  readonly submitButton: Locator;

  constructor(private readonly page: Page) {
    this.input = page.getByRole('combobox', { name: 'Session source input' });
    this.sessionName = page.getByRole('textbox', { name: /^Session Name/ });
    this.typeGroup = page.getByRole('radiogroup', { name: 'Session Type' });
    this.submitButton = page.getByTestId('omnibar-create-session-button');
  }

  /** Loads the app and opens the omnibar in creation mode. Needs at least one (seeded) session. */
  async open(): Promise<void> {
    await this.page.goto(baseUrl(), { waitUntil: 'domcontentloaded' });
    // A rendered session means the app has mounted; a shortcut pressed before that is dropped.
    await expect(this.page.locator('[data-testid="session-row"], [data-testid="session-card"]').first()).toBeVisible({
      timeout: 15000,
    });
    await this.page.keyboard.press('Control+Shift+K');
    await expect(this.typeGroup).toBeVisible({ timeout: 5000 });
  }

  typeRadio(type: SessionType): Locator {
    return this.typeGroup.getByRole('radio', { name: SESSION_TYPE_LABELS[type] });
  }

  /** Expands "More" if `type` is an advanced one that is still hidden. */
  async revealType(type: SessionType): Promise<void> {
    if (!ADVANCED_TYPES.has(type)) return;
    const toggle = this.typeGroup.getByRole('button', { name: /More|Less/ });
    if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
  }

  async selectType(type: SessionType): Promise<void> {
    await this.revealType(type);
    await this.typeRadio(type).click();
  }
}

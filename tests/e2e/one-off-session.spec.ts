import { FEATURE_CATALOG } from '../../web-app/src/lib/features';
// Features: one-off-session — mapped from @feature annotation
const _features = [
  FEATURE_CATALOG['session-create'],
] as const;
import { test, expect } from '@playwright/test';
import { OmnibarPage } from './pages/OmnibarPage';

test.describe('one-off session creation', () => {
  test('shows one-off option in creation panel', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // The One-off radio option must be visible
    await expect(omnibar.typeRadio('one_off')).toBeVisible({ timeout: 5000 });
  });

  test('hides path input when one-off is selected', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // Select the One-off option
    await omnibar.selectType('one_off');

    // Path / directory input must not be visible
    await expect(page.getByPlaceholder(/path|directory|repo/i)).not.toBeVisible();

    // Session name input must still be visible and required
    await expect(page.getByRole('textbox', { name: /^Session Name/ })).toBeVisible();
  });

  test('creation panel stays visible while typing session name', async ({ page }) => {
    // Regression: typing in the Session Name field used to trigger the detection
    // useEffect (sessionName was in its dep array), which reset mode to discovery
    // when the main input was empty, collapsing the creation panel mid-typing.
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    await omnibar.selectType('one_off');

    const nameInput = page.getByRole('textbox', { name: /^Session Name/ });
    await expect(nameInput).toBeVisible({ timeout: 5000 });

    // Type character-by-character — each keystroke previously triggered the bug
    await nameInput.pressSequentially('my-one-off-session', { delay: 30 });

    // Creation panel (radio group) must still be present after typing the full name
    await expect(omnibar.typeRadio('one_off')).toBeVisible();
    await expect(nameInput).toHaveValue('my-one-off-session');

    // Submit button must be enabled (session name is all that's required for one-off)
    await expect(omnibar.submitButton).toBeEnabled();
  });

  test('creates session with one_off flag', async ({ page }) => {
    const omnibar = new OmnibarPage(page);
    await omnibar.open();

    // Select One-off and fill title via the labelled Session Name field
    await omnibar.selectType('one_off');
    await page.getByRole('textbox', { name: /^Session Name/ }).fill('e2e-one-off-test');

    // Intercept the CreateSession RPC to verify one_off is set
    const requestPromise = page.waitForRequest(
      (req) => req.url().includes('CreateSession') && req.method() === 'POST'
    );

    await omnibar.submitButton.click();

    const request = await requestPromise;
    const body = request.postDataJSON();
    expect(body.sessionType).toBe('SESSION_TYPE_ONE_OFF');
    expect(body.path ?? '').toBe('');
  });
});

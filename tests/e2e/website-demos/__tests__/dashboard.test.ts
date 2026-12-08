// @feature website-demos
import { describe, expect, test } from 'bun:test';
import type { Page } from '@playwright/test';
import { terminalConnected } from '../dashboard';

/** A page whose getByText records each wait, so the order and the states are visible. */
function fakePage(log: string[]): Page {
  return {
    getByText: (matcher: string | RegExp) => ({
      first: () => ({
        waitFor: async (opts: { state?: string } = {}) => {
          log.push(`${String(matcher)}:${opts.state ?? 'visible'}`);
        },
      }),
    }),
  } as unknown as Page;
}

describe('terminalConnected', () => {
  test('waits for Connected, the loading overlay to go, failure text to be absent and Connected to still show', async () => {
    const log: string[] = [];
    await terminalConnected(fakePage(log));
    expect(log).toHaveLength(4);
    expect(log[0]).toBe('Connected:visible');
    expect(log[1]).toContain('Initializing terminal');
    expect(log[1]).toEndWith(':hidden');
    expect(log[2]).toContain('Reconnecting');
    expect(log[2]).toContain('Terminal unavailable');
    expect(log[2]).toEndWith(':hidden');
    expect(log[3]).toBe('Connected:visible');
  });
});

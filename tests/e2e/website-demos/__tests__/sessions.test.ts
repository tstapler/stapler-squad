// @feature website-demos
import { afterEach, describe, expect, test } from 'bun:test';
import { createSession, deleteCreatedSessions } from '../sessions';

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

/** A server holding `sessions`; DeleteSession calls are recorded. */
function fakeServer(sessions: { id: string; title: string }[]) {
  const deleted: string[] = [];
  globalThis.fetch = (async (url: string, init: { body: string }) => {
    if (url.endsWith('/DeleteSession')) deleted.push((JSON.parse(init.body) as { id: string }).id);
    return new Response(JSON.stringify(url.endsWith('/ListSessions') ? { sessions } : {}));
  }) as unknown as typeof fetch;
  return { sessions, deleted };
}

function fakePage(origin: string, createdId?: string) {
  return {
    url: () => (createdId ? `${origin}/?session=${createdId}` : `${origin}/`),
    waitForURL: async () => {
      if (!createdId) throw new Error('never navigated');
    },
  } as never;
}

describe('session cleanup', () => {
  test('deletes only the session the scene created, not others with the same title', async () => {
    const server = fakeServer([{ id: 'mine-before', title: 'fix-checkout' }]);
    const id = await createSession(fakePage('http://localhost:11', 'new-1'), /^fix-checkout$/, async () => {
      server.sessions.push({ id: 'new-1', title: 'fix-checkout' });
    });
    expect(id).toBe('new-1');
    await deleteCreatedSessions('http://localhost:11');
    await deleteCreatedSessions('http://localhost:11');
    expect(server.deleted).toEqual(['new-1']);
  });

  test('a creation that never navigates still cleans up only what appeared meanwhile', async () => {
    const server = fakeServer([{ id: 'old', title: 'Topic Synthesis 1' }]);
    const run = createSession(fakePage('http://localhost:12'), /^Topic Synthesis /, async () => {
      server.sessions.push({ id: 'new-2', title: 'Topic Synthesis 2' }, { id: 'other', title: 'unrelated' });
    });
    await expect(run).rejects.toThrow(/never navigated/);
    await deleteCreatedSessions('http://localhost:12');
    expect(server.deleted).toEqual(['new-2']);
  });

  test('a scene that created nothing deletes nothing', async () => {
    const server = fakeServer([{ id: 'old', title: 'fix-checkout' }]);
    await deleteCreatedSessions('http://localhost:13');
    expect(server.deleted).toEqual([]);
  });
});

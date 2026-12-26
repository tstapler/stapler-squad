// @feature website-demos
import { describe, expect, test } from 'bun:test';
import { DEMO_LOGS, UNPUBLISHABLE, logsReply } from '../logs';

describe('logs still fixture', () => {
  test('rows are fixed, newest first and carry nothing unpublishable', () => {
    const reply = logsReply(new Date('2026-11-10T12:00:00Z'));
    expect(reply.totalCount).toBe(DEMO_LOGS.length);
    expect(reply.entries[0].timestamp).toBe('2026-11-10T11:59:00.000Z');
    const times = reply.entries.map((e) => Date.parse(e.timestamp));
    expect(times).toEqual([...times].sort((a, b) => b - a));
    for (const row of reply.entries) expect(`${row.level} ${row.message} ${row.source}`).not.toMatch(UNPUBLISHABLE);
  });

  test('host names, home paths and errors are unpublishable', () => {
    for (const bad of ['box.tail1.ts.net', 'mybox.local', 'db.internal', '/home/someone', 'ERROR failed']) expect(bad).toMatch(UNPUBLISHABLE);
  });
});

// The Logs Viewer still must never show the capture server's own log.
import { describe, expect, it, vi } from 'vitest';
import { DEMO_LOGS, LOG_ROUTE, showDemoLogs } from '../../../tests/e2e/website-demos/logs.ts';
import { CARD_SHOTS } from '../../../tests/e2e/website-demos/shotlists/cards.ts';
import { newShotContext } from '../../../tests/e2e/website-demos/shots.ts';

describe('logs-viewer still', () => {
	const spec = CARD_SHOTS.map((card) => card.spec).find((shot) => shot.route === '/logs')!;

	it('is served from the fixture route before anything is captured', async () => {
		const routed = new Error('routed');
		let pattern: unknown;
		const page = {
			route: async (p: unknown) => {
				pattern = p;
				throw routed;
			},
		};
		expect(spec.seeded).toBe('route');
		await expect(spec.prepare!(page as never)).rejects.toBe(routed);
		expect(pattern).toBe(LOG_ROUTE);
	});

	it("honours the live tail's startTime, so a re-read does not repeat the rows", async () => {
		vi.stubEnv('DEMO_REF_TIME', '2026-11-10T12:00:00Z');
		const routed = new Error('routed');
		let handler!: (route: unknown) => Promise<void>;
		const page = {
			route: async (_: unknown, h: typeof handler) => {
				handler = h;
			},
			reload: async () => {
				throw routed;
			},
		};
		await expect(showDemoLogs(page as never)).rejects.toBe(routed);
		const rowsFor = async (body: { startTime?: string }) => {
			let json!: { entries: { timestamp: string }[]; totalCount: number };
			await handler({ request: () => ({ postDataJSON: () => body }), fulfill: async (r: { json: typeof json }) => (json = r.json) });
			expect(json.totalCount).toBe(json.entries.length);
			return json.entries.map((e) => e.timestamp);
		};

		const all = await rowsFor({});
		expect(all).toHaveLength(DEMO_LOGS.length);
		// The poll asks from just before the newest row: only that row comes back.
		expect(await rowsFor({ startTime: '2026-11-10T11:58:58Z' })).toEqual([all[0]]);
		expect(await rowsFor({ startTime: all[2] })).toEqual(all.slice(0, 3));
		// A window starting before the rows, or a reference time long past, still gets everything.
		expect(await rowsFor({ startTime: '2026-11-10T11:00:00Z' })).toEqual(all);
		expect(await rowsFor({ startTime: '2026-11-11T00:00:00Z' })).toEqual(all);
		vi.unstubAllEnvs();
	});

	it('is captured in UTC, so the page does not print the capture time zone', async () => {
		let options: { timezoneId?: string } = {};
		const browser = {
			newContext: async (o: { timezoneId?: string }) => {
				options = o;
				return {};
			},
		};
		await newShotContext(browser as never, {} as never);
		expect(options.timezoneId).toBe('UTC');
	});
});

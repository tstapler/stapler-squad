// The Logs Viewer still must never show the capture server's own log.
import { describe, expect, it } from 'vitest';
import { LOG_ROUTE } from '../../../tests/e2e/website-demos/logs.ts';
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

// The recorder publishes what the page shows, and Settings lists the capture host's names.
import { describe, expect, it } from 'vitest';
import { initContext } from '../../../tests/e2e/website-demos/recorder.ts';

type Handler = (route: unknown) => Promise<void>;

async function serverInfoRoute(): Promise<{ pattern: RegExp; handler: Handler }> {
	let registered: { pattern: RegExp; handler: Handler } | undefined;
	const context = {
		route: async (pattern: RegExp, handler: Handler) => {
			registered = { pattern, handler };
		},
		clock: { setFixedTime: async () => undefined },
		addInitScript: async () => undefined,
	};
	await initContext(context as never, 'grimdark');
	return registered!;
}

describe('recorder capture-host filter', () => {
	it('strips every field that names the capture host and keeps the rest', async () => {
		const { pattern, handler } = await serverInfoRoute();
		const real = {
			hostnames: ['capture-box.example.test'],
			https_url: 'https://capture-box.example.test:8444',
			ca_pem_path: '/somewhere/tls-ca.pem',
			binary_path: '/somewhere/stapler-squad',
			programs: ['/somewhere/bin/claude'],
			tls_enabled: false,
		};
		let sent: unknown;
		await handler({
			fetch: async () => ({ json: async () => real }),
			fulfill: async (o: { json: unknown }) => {
				sent = o.json;
			},
		});
		expect(pattern.test('http://localhost:1/api/server-info')).toBe(true);
		expect(sent).toEqual({ hostnames: [], programs: [], https_url: '', ca_pem_path: '', binary_path: '', tls_enabled: false });
	});

	it('matches the endpoint with a query string or fragment, and nothing else', async () => {
		const { pattern } = await serverInfoRoute();
		for (const suffix of ['?t=1', '?', '#x']) expect(pattern.test(`http://localhost:1/api/server-info${suffix}`), suffix).toBe(true);
		for (const other of ['/api/server-information', '/api/server-info-v2', '/api/other']) expect(pattern.test(`http://localhost:1${other}`), other).toBe(false);
	});

	it('aborts, rather than passing the response through, when it cannot filter it', async () => {
		const { handler } = await serverInfoRoute();
		const calls: string[] = [];
		await handler({
			fetch: async () => ({ json: async () => Promise.reject(new SyntaxError('not JSON')) }),
			fulfill: async () => calls.push('fulfill'),
			continue: async () => calls.push('continue'),
			abort: async () => {
				calls.push('abort');
			},
		});
		expect(calls).toEqual(['abort']);
	});
});

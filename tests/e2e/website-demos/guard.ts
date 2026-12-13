// @feature website-demos
// The recorder turns on flags, types into sessions and deletes them, so it only does that
// to a server the demo seeder filled. TEST_SERVER_URL can point anywhere.
import { NoRetryError } from './retry';

/** Directory below the server's HOME that `seed rpc` creates; mirrors scenario.DemoMarker. */
export const DEMO_MARKER = '.ssq-website-demo-server';
/** The installed service's main and remote-access ports. */
const LIVE_PORTS: readonly string[] = ['8543', '8444'];

export class NotDemoServerError extends NoRetryError {}

/** Throws unless baseURL is a seeded demo server. Only read-only calls are made. */
export async function assertDemoServer(baseURL: string, fetchFn: typeof fetch = fetch): Promise<void> {
  const url = new URL(baseURL);
  if (LIVE_PORTS.includes(url.port)) throw new NotDemoServerError(`refusing to record against ${url.origin}: port ${url.port} belongs to the live service`);
  const res = await fetchFn(`${baseURL}/api/session.v1.SessionService/ListPathCompletions`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pathPrefix: `~/${DEMO_MARKER}`, maxResults: 1 }),
  });
  if (!res.ok) throw new NotDemoServerError(`cannot check ${url.origin} for the demo marker: HTTP ${res.status}`);
  const { pathExists } = (await res.json()) as { pathExists?: boolean };
  if (!pathExists) {
    throw new NotDemoServerError(`refusing to record against ${url.origin}: no ~/${DEMO_MARKER} there; seed it with \`go run ./tests/demo/seed rpc\` (scratch HOME only)`);
  }
}

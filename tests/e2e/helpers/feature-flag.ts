import { expect, type APIRequestContext } from '@playwright/test';
import { baseUrl } from './base-url';

const BASE_URL = baseUrl();
const rpc = (name: string) => `${BASE_URL}/api/session.v1.SessionService/${name}`;
const json = { 'Content-Type': 'application/json' };

export async function flagEnabled(request: APIRequestContext, name: string, scope?: string): Promise<boolean> {
  const res = await request.post(rpc('GetFeatureFlags'), { headers: json, data: {} });
  type Row = { name: string; enabled?: boolean; scopes?: { scope: string; enabled?: boolean }[] };
  const flag = ((await res.json()).flags as Row[]).find((f) => f.name === name);
  return (scope ? flag?.scopes?.find((s) => s.scope === scope) : flag)?.enabled ?? false;
}

/** Sets a flag, or one scope of it, on the isolated test server and reads it back. */
export async function setFlag(request: APIRequestContext, name: string, enabled: boolean, scope?: string): Promise<void> {
  const mutation = enabled ? 'FLAG_MUTATION_SET_ENABLED' : 'FLAG_MUTATION_SET_DISABLED';
  await request.post(rpc('UpdateFeatureFlag'), { headers: json, data: scope ? { name, scope, mutation } : { name, enabled } });
  expect(await flagEnabled(request, name, scope)).toBe(enabled);
}

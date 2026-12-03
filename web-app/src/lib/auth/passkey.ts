/**
 * Passkey authentication client utilities.
 * Uses @simplewebauthn/browser to handle the browser WebAuthn ceremony.
 */

// Loaded on use: the WebAuthn ceremony code is only needed at sign-in or passkey registration, not first paint.
const webauthn = () => import("@simplewebauthn/browser");

/** How the current session was established (server `method`; absent for a Bearer token or when signed out). */
export type AuthMethod = "local_code" | "passkey" | "token" | "unknown";

/** A way to sign in, from `login_methods`. */
export type LoginMethod = "local_code" | "passkey";

/** Raw /auth/status body. The optional fields are absent on servers that predate them (legacy: passkey only). */
export interface AuthStatus {
  auth_enabled: boolean;
  has_credentials: boolean;
  authenticated: boolean;
  setup_active: boolean;
  method?: AuthMethod;
  expires_at?: string;
  expires_in_seconds?: number;
  login_methods?: LoginMethod[];
  local_token_header_hint?: string;
}

/** Why the status fetch failed: a proxy sign-in page (`html`), no response (`network`) or a non-2xx (`non-ok`). */
export type AuthStatusErrorKind = "html" | "network" | "non-ok";

export class AuthStatusError extends Error {
  readonly kind: AuthStatusErrorKind;
  constructor(kind: AuthStatusErrorKind, message: string) {
    super(message);
    this.name = "AuthStatusError";
    this.kind = kind;
  }
}

/** Returns the /auth base URL using the current origin. */
function authBase(): string {
  // Explicit override always wins, even in the browser (e.g. `next dev`
  // running on its own port against a separately-ported backend).
  const apiUrl = process.env.NEXT_PUBLIC_API_URL;
  if (apiUrl) {
    const origin = apiUrl.replace(/\/api\/?$/, "");
    return origin + "/auth";
  }

  if (typeof window !== "undefined") {
    return window.location.origin + "/auth";
  }
  return "http://localhost:8543/auth";
}

/**
 * Fetch the current auth status. Strict: anything that is not a 2xx JSON body rejects with an
 * AuthStatusError, so callers never mistake a failure (or a proxy's HTML page) for "auth is off".
 */
export async function getAuthStatus(): Promise<AuthStatus> {
  let resp: Response;
  try {
    resp = await fetch(`${authBase()}/status`, {
      credentials: "include",
      cache: "no-store",
    });
  } catch (err) {
    throw new AuthStatusError("network", err instanceof Error ? err.message : "network error");
  }
  if (!resp.ok) {
    throw new AuthStatusError("non-ok", `auth status failed: ${resp.status}`);
  }
  const contentType = resp.headers?.get("content-type") ?? "";
  if (!contentType.toLowerCase().includes("json")) {
    throw new AuthStatusError("html", `auth status returned ${contentType || "no content type"}`);
  }
  try {
    return (await resp.json()) as AuthStatus;
  } catch {
    throw new AuthStatusError("html", "auth status body is not JSON");
  }
}

/**
 * Register a new passkey.
 * If a setupToken is provided it is passed as a query param (first-device bootstrap).
 */
export async function registerPasskey(setupToken?: string): Promise<void> {
  const base = authBase();

  // 1. Begin registration – server returns ceremony key + WebAuthn options
  const beginParams = setupToken ? `?setup_token=${setupToken}` : "";
  const beginResp = await fetch(`${base}/register/begin${beginParams}`, {
    method: "POST",
    credentials: "include",
  });
  if (!beginResp.ok) {
    const text = await beginResp.text();
    throw new Error(`begin registration failed: ${text}`);
  }
  const { ceremony_key, options } = await beginResp.json();

  // go-webauthn wraps options as { publicKey: {...} } per the W3C spec.
  // @simplewebauthn/browser expects the flat inner PublicKeyCredentialCreationOptionsJSON.
  const credential = await (await webauthn()).startRegistration({ optionsJSON: options.publicKey });

  // 3. Finish registration – send credential back to server
  const finishResp = await fetch(
    `${base}/register/finish?ceremony_key=${ceremony_key}${setupToken ? `&setup_token=${setupToken}` : ""}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(credential),
      credentials: "include",
    }
  );
  if (!finishResp.ok) {
    const text = await finishResp.text();
    throw new Error(`finish registration failed: ${text}`);
  }
}

/** Authenticate with an existing passkey. */
export async function loginWithPasskey(): Promise<void> {
  const base = authBase();

  // 1. Begin login
  const beginResp = await fetch(`${base}/login/begin`, {
    method: "POST",
    credentials: "include",
  });
  if (!beginResp.ok) {
    const text = await beginResp.text();
    throw new Error(`begin login failed: ${text}`);
  }
  const { ceremony_key, options } = await beginResp.json();

  // go-webauthn wraps options as { publicKey: {...} } per the W3C spec.
  // @simplewebauthn/browser expects the flat inner PublicKeyCredentialRequestOptionsJSON.
  const credential = await (await webauthn()).startAuthentication({ optionsJSON: options.publicKey });

  // 3. Finish login
  const finishResp = await fetch(
    `${base}/login/finish?ceremony_key=${ceremony_key}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(credential),
      credentials: "include",
    }
  );
  if (!finishResp.ok) {
    const text = await finishResp.text();
    throw new Error(`finish login failed: ${text}`);
  }
}

/** Log out (revoke the current session cookie). Resolves to whether the server accepted it; rejects when offline. */
export async function logout(): Promise<boolean> {
  const resp = await fetch(`${authBase()}/logout`, {
    method: "POST",
    credentials: "include",
  });
  return resp.ok;
}

export interface InviteResponse {
  token: string;
  registration_url: string;
  ca_url: string;
  reg_qr_data_url: string;
  ca_qr_data_url: string;
  expires_at: string;
  ttl_seconds: number;
}

export interface CredentialInfo {
  id: string;
  display_name: string;
  created_at: string;
  last_used_at: string | null;
  sign_count: number;
  /** Address the passkey was registered on; absent for older and LAN passkeys. */
  rp_id?: string;
}

/** Generate a new one-time invite (requires authenticated session). */
export async function generateInvite(label: string): Promise<InviteResponse> {
  const resp = await fetch(`${authBase()}/invite/generate`, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ label }),
  });
  if (!resp.ok) {
    const text = await resp.text();
    throw new Error(`generate invite failed: ${text}`);
  }
  return resp.json();
}

/** List all registered passkeys (requires authenticated session). */
export async function listCredentials(): Promise<CredentialInfo[]> {
  const resp = await fetch(`${authBase()}/credentials`, {
    credentials: "include",
  });
  if (!resp.ok) {
    const text = await resp.text();
    throw new Error(`list credentials failed: ${text}`);
  }
  const data = await resp.json();
  return data.credentials ?? [];
}

/** Revoke a passkey by its hex ID (requires authenticated session). */
export async function revokeCredential(id: string): Promise<{ ok: boolean; last_credential: boolean }> {
  const resp = await fetch(`${authBase()}/credentials/${id}/revoke`, {
    method: "POST",
    credentials: "include",
  });
  if (!resp.ok) {
    const text = await resp.text();
    throw new Error(`revoke credential failed: ${text}`);
  }
  return resp.json();
}

import { AuthStatusError, getAuthStatus, logout } from "../passkey";

// authBase() is not exported, so we exercise it indirectly through
// getAuthStatus(), asserting on the URL that `fetch` was called with.
describe("authBase (via getAuthStatus)", () => {
  const originalEnvValue = process.env.NEXT_PUBLIC_API_URL;
  const mockAuthStatus = {
    auth_enabled: true,
    has_credentials: true,
    authenticated: false,
    setup_active: false,
  };

  beforeEach(() => {
    global.fetch = jest.fn().mockResolvedValue({
      ok: true,
      headers: new Headers({ "content-type": "application/json" }),
      json: async () => mockAuthStatus,
    }) as unknown as typeof fetch;
  });

  afterEach(() => {
    if (originalEnvValue === undefined) {
      delete process.env.NEXT_PUBLIC_API_URL;
    } else {
      process.env.NEXT_PUBLIC_API_URL = originalEnvValue;
    }
    jest.restoreAllMocks();
  });

  it("uses the derived override base when NEXT_PUBLIC_API_URL is set, even with window defined", async () => {
    // jsdom test environment always defines `window`; the override must
    // still win over the same-origin browser assumption (Epic 2.1).
    expect(typeof window).not.toBe("undefined");

    process.env.NEXT_PUBLIC_API_URL = "http://localhost:54211/api";

    await getAuthStatus();

    expect(global.fetch).toHaveBeenCalledWith(
      "http://localhost:54211/auth/status",
      expect.anything()
    );
  });

  it("falls back to window.location.origin + /auth when NEXT_PUBLIC_API_URL is unset", async () => {
    delete process.env.NEXT_PUBLIC_API_URL;

    await getAuthStatus();

    expect(global.fetch).toHaveBeenCalledWith(
      window.location.origin + "/auth/status",
      expect.anything()
    );
  });
});

describe("getAuthStatus strictness", () => {
  const legacyBody = { auth_enabled: true, has_credentials: false, authenticated: false, setup_active: false };

  afterEach(() => {
    jest.restoreAllMocks();
  });

  function respond(init: { ok?: boolean; status?: number; contentType?: string; body?: unknown }): void {
    global.fetch = jest.fn().mockResolvedValue({
      ok: init.ok ?? true,
      status: init.status ?? 200,
      headers: new Headers({ "content-type": init.contentType ?? "application/json" }),
      json: async () => init.body ?? legacyBody,
    }) as unknown as typeof fetch;
  }

  it("getAuthStatus_should_LeaveLoginMethodsUndefined_When_FieldAbsent", async () => {
    respond({});

    const status = await getAuthStatus();

    expect(status.login_methods).toBeUndefined();
    expect(status.method).toBeUndefined();
  });

  it("getAuthStatus_should_ParseOptionalFields_When_ServerSendsThem", async () => {
    respond({ body: { ...legacyBody, authenticated: true, method: "local_code", expires_in_seconds: 600, login_methods: ["local_code"] } });

    const status = await getAuthStatus();

    expect(status).toMatchObject({ method: "local_code", expires_in_seconds: 600, login_methods: ["local_code"] });
  });

  it("getAuthStatus_should_RejectWithAuthStatusError_When_ContentTypeIsHtml", async () => {
    respond({ contentType: "text/html; charset=utf-8" });

    await expect(getAuthStatus()).rejects.toMatchObject({ name: "AuthStatusError", kind: "html" });
    expect(global.fetch).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({ cache: "no-store" }));
  });

  it("getAuthStatus_should_RejectWithKindNetwork_When_FetchThrows", async () => {
    global.fetch = jest.fn().mockRejectedValue(new TypeError("Failed to fetch")) as unknown as typeof fetch;

    const err = await getAuthStatus().catch((e) => e);

    expect(err).toBeInstanceOf(AuthStatusError);
    expect(err.kind).toBe("network");
  });

  it("getAuthStatus_should_RejectWithKindNonOk_When_Non2xx", async () => {
    respond({ ok: false, status: 502 });

    await expect(getAuthStatus()).rejects.toMatchObject({ kind: "non-ok" });
  });
});

describe("logout", () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it("logout_should_ResolveOk_When_ServerAccepts", async () => {
    global.fetch = jest.fn().mockResolvedValue({ ok: true }) as unknown as typeof fetch;

    await expect(logout()).resolves.toBe(true);
    expect(global.fetch).toHaveBeenCalledWith(expect.stringMatching(/\/auth\/logout$/), expect.objectContaining({ method: "POST" }));
  });

  it("logout_should_ResolveNotOk_When_ServerRefuses", async () => {
    global.fetch = jest.fn().mockResolvedValue({ ok: false }) as unknown as typeof fetch;

    await expect(logout()).resolves.toBe(false);
  });
});

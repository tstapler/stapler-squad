import { act, render, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { markSessionAuthenticated, onSessionExpired } from "@/lib/auth/authEvents";
import { AuthStatusError, getAuthStatus, type AuthStatus } from "@/lib/auth/passkey";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import { AuthProvider, useAuth } from "../AuthContext";

jest.mock("@/lib/auth/passkey", () => ({
  ...jest.requireActual("@/lib/auth/passkey"),
  getAuthStatus: jest.fn(),
  logout: jest.fn(),
}));
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { assignedLocations } = require("@/lib/nav/impl.memory") as { assignedLocations: string[] };

const mockedStatus = getAuthStatus as jest.MockedFunction<typeof getAuthStatus>;

const base: AuthStatus = { auth_enabled: true, has_credentials: false, authenticated: true, setup_active: false };
const wrapper = ({ children }: { children: ReactNode }) => <AuthProvider>{children}</AuthProvider>;

async function mount() {
  const hook = renderHook(() => useAuth(), { wrapper });
  await act(async () => undefined);
  return hook;
}

describe("AuthProvider", () => {
  // Warm the lazy chunks so no test depends on a cold import finishing inside a timeout.
  beforeAll(async () => {
    await Promise.all([import("@/lib/auth/ExpiryWatcher"), import("@/lib/auth/SessionClockDriver")]);
  });
  beforeEach(() => {
    jest.useFakeTimers({ now: new Date("2026-11-30T12:00:00Z") });
    mockedStatus.mockReset();
    assignedLocations.length = 0;
    markSessionAuthenticated();
    window.history.pushState(null, "", "/sessions/abc");
  });
  afterEach(() => {
    jest.useRealTimers();
  });

  it("AuthProvider_should_SetLoadStateErrorAndKeepAuthEnabled_When_FetchRejects", async () => {
    mockedStatus.mockResolvedValueOnce({ ...base, authenticated: false });
    const { result } = await mount();
    expect(result.current.authEnabled).toBe(true);

    mockedStatus.mockRejectedValueOnce(new AuthStatusError("html", "proxy page"));
    await act(async () => {
      await result.current.refresh();
    });

    expect(result.current.loadState).toBe("error");
    expect(result.current.hasLoaded).toBe(true);
    expect(result.current.errorKind).toBe("html");
    expect(result.current.authEnabled).toBe(true);
    expect(result.current.loading).toBe(false);
    expect(assignedLocations).toEqual([]);
  });

  it("AuthProvider_should_NotForceAuthDisabled_When_FirstFetchFails", async () => {
    mockedStatus.mockRejectedValueOnce(new AuthStatusError("network", "offline"));

    const { result } = await mount();

    expect(result.current.loadState).toBe("error");
    expect(result.current.errorKind).toBe("network");
    expect(result.current.hasLoaded).toBeUndefined();
    expect(result.current.loading).toBe(false);
    expect(assignedLocations).toEqual([]);
  });

  it("AuthProvider_should_ExposeMethodExpiryAndLoginMethods_When_StatusLoads", async () => {
    mockedStatus.mockResolvedValueOnce({ ...base, method: "local_code", expires_in_seconds: 600, login_methods: ["local_code"], local_token_header_hint: "x/y", passkey_rp_id: "app.example.test" });

    const both = renderHook(() => ({ auth: useAuth(), clock: useSessionClockValue() }), { wrapper });
    await act(async () => undefined);

    expect(both.result.current.auth).toMatchObject({
      loadState: "ready",
      method: "local_code",
      expiresInSeconds: 600,
      loginMethods: ["local_code"],
      localTokenHeaderHint: "x/y",
      passkeyRpId: "app.example.test",
    });
    expect(both.result.current.clock).toEqual({ remainingSeconds: 600, warning: "soon" });
  });

  it("AuthProvider_should_NotRerenderUseAuthConsumers_When_ClockTicks", async () => {
    mockedStatus.mockResolvedValue({ ...base, expires_in_seconds: 600 });
    let authRenders = 0;
    let clockRenders = 0;
    const Probe = () => {
      useAuth();
      authRenders++;
      return null;
    };
    const ClockProbe = () => {
      useSessionClockValue();
      clockRenders++;
      return null;
    };
    render(
      <AuthProvider>
        <Probe />
        <ClockProbe />
      </AuthProvider>,
    );
    await act(async () => undefined);
    const before = { authRenders, clockRenders };

    await act(async () => void jest.advanceTimersByTime(10_000));

    expect(authRenders).toBe(before.authRenders);
    expect(clockRenders).toBeGreaterThan(before.clockRenders);
  });

  it("AuthProvider_should_FetchStatusOncePerLoad_When_Mounted", async () => {
    mockedStatus.mockResolvedValue(base);

    await mount();

    expect(mockedStatus).toHaveBeenCalledTimes(1);
  });

  it("AuthProvider_should_NotPoll_When_NoFocusOrVisibilityEvent", async () => {
    mockedStatus.mockResolvedValue(base);
    await mount();

    await act(async () => void jest.advanceTimersByTime(10 * 60_000));

    expect(mockedStatus).toHaveBeenCalledTimes(1);
  });

  it("AuthProvider_should_NotRefreshMoreOftenThan30s_When_FocusEventsBurst", async () => {
    mockedStatus.mockResolvedValue(base);
    const { result } = await mount();
    mockedStatus.mockClear();

    for (let i = 0; i < 10; i++) {
      await act(async () => {
        window.dispatchEvent(new Event("focus"));
        document.dispatchEvent(new Event("visibilitychange"));
        jest.advanceTimersByTime(2000);
      });
    }
    expect(mockedStatus.mock.calls.length).toBeLessThanOrEqual(1);
    expect(mockedStatus).not.toHaveBeenCalled();

    await act(async () => void jest.advanceTimersByTime(result.current.refreshIntervalMs ?? 0));
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
      window.dispatchEvent(new Event("focus"));
    });

    expect(result.current.refreshIntervalMs).toBe(30000);
    expect(mockedStatus).toHaveBeenCalledTimes(1);
  });

  it("AuthProvider_should_CallExpiredHandlerOnce_When_ClockExpiryConfirmedUnauthenticated", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    mockedStatus.mockResolvedValueOnce({ ...base, expires_in_seconds: 5 });
    await mount();
    mockedStatus.mockResolvedValue({ ...base, authenticated: false });

    await act(async () => void jest.advanceTimersByTime(6000));

    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith({ reason: "expired" });
    expect(assignedLocations).toEqual([]);
    off();
  });

  it("AuthProvider_should_NotCallExpiredHandler_When_ConfirmingRefetchAuthenticated", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    mockedStatus.mockResolvedValueOnce({ ...base, expires_in_seconds: 5 });
    await mount();
    mockedStatus.mockResolvedValue({ ...base, expires_in_seconds: 43200 });

    await act(async () => void jest.advanceTimersByTime(6000));

    expect(handler).not.toHaveBeenCalled();
    off();
  });

  it("AuthProvider_should_RedirectToLoginWithNext_When_ExpiredAndNoHandler", async () => {
    mockedStatus.mockResolvedValueOnce({ ...base, expires_in_seconds: 5 });
    await mount();
    mockedStatus.mockResolvedValue({ ...base, authenticated: false });

    await act(async () => void jest.advanceTimersByTime(6000));

    expect(assignedLocations).toEqual(["/login?reason=expired&next=%2Fsessions%2Fabc"]);
  });

  it("AuthProvider_should_NotTreatSignedOutVisitorAsExpired_When_NeverAuthenticated", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    mockedStatus.mockResolvedValue({ ...base, authenticated: false });

    await mount();

    expect(handler).not.toHaveBeenCalled();
    off();
  });

  it("AuthProvider_should_CountDownAndChangeWarning_When_RealLazyDriverRuns", async () => {
    mockedStatus.mockResolvedValue({ ...base, expires_in_seconds: 700 });
    const seen: { remainingSeconds: number | undefined; warning: string }[] = [];
    const ClockProbe = () => {
      seen.push(useSessionClockValue());
      return null;
    };
    render(
      <AuthProvider>
        <ClockProbe />
      </AuthProvider>,
    );
    await act(async () => undefined);
    expect(seen[seen.length - 1]).toEqual({ remainingSeconds: 700, warning: "none" });

    await act(async () => void jest.advanceTimersByTime(30_000));
    expect(seen[seen.length - 1].remainingSeconds).toBe(670);

    await act(async () => void jest.advanceTimersByTime(70_000));
    expect(seen[seen.length - 1]).toEqual({ remainingSeconds: 600, warning: "soon" });
  });

  it("AuthProvider_should_CallExpiredHandler_When_StatusFlipsToUnauthenticatedWithoutClockExpiry", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    mockedStatus.mockResolvedValueOnce({ ...base, expires_in_seconds: 43200 });
    const { result } = await mount();
    mockedStatus.mockResolvedValue({ ...base, authenticated: false });

    await act(async () => {
      await result.current.refresh();
    });

    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith({ reason: "expired" });
    off();
  });

  it("AuthProvider_should_RenderChildren_When_Mounted", async () => {
    mockedStatus.mockResolvedValue(base);
    const { findByText } = render(<AuthProvider>hello</AuthProvider>);

    expect(await findByText("hello")).toBeTruthy();
  });
});

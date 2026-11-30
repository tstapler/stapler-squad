import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { markSessionAuthenticated, onSessionExpired } from "@/lib/auth/authEvents";
import { getAuthStatus, logout as doLogout } from "@/lib/auth/passkey";
import { registerSocketCloser } from "@/lib/transport/socketRegistry";
import { AuthProvider, useAuth } from "../AuthContext";

jest.mock("@/lib/auth/passkey", () => ({
  ...jest.requireActual("@/lib/auth/passkey"),
  getAuthStatus: jest.fn(),
  logout: jest.fn(),
}));
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { assignedLocations } = require("@/lib/nav/impl.memory") as typeof import("@/lib/nav/impl.memory");

const mockedStatus = getAuthStatus as jest.MockedFunction<typeof getAuthStatus>;
const mockedLogout = doLogout as jest.MockedFunction<typeof doLogout>;
const wrapper = ({ children }: { children: ReactNode }) => <AuthProvider>{children}</AuthProvider>;

async function mount() {
  const hook = renderHook(() => useAuth(), { wrapper });
  await act(async () => undefined);
  return hook;
}

describe("AuthProvider logout", () => {
  beforeEach(() => {
    mockedStatus.mockReset().mockResolvedValue({ auth_enabled: true, has_credentials: false, authenticated: true, setup_active: false });
    mockedLogout.mockReset();
    assignedLocations.length = 0;
    markSessionAuthenticated();
  });

  it("logout_should_CloseSocketsThenRevokeThenNavigate_When_DoLogoutResolves", async () => {
    const order: string[] = [];
    const off = registerSocketCloser(() => order.push("close"));
    mockedLogout.mockImplementation(async () => {
      order.push("revoke");
      return true;
    });
    const { result } = await mount();

    let outcome: { ok: boolean } | undefined;
    await act(async () => {
      outcome = await result.current.logout();
    });
    off();

    expect(order).toEqual(["close", "revoke"]);
    expect(mockedLogout).toHaveBeenCalledTimes(1);
    expect(assignedLocations).toEqual(["/login?reason=signed_out"]);
    expect(outcome).toEqual({ ok: true });
  });

  it("logout_should_CloseSocketsAndReturnNotOkWithoutNavigating_When_DoLogoutRejects", async () => {
    const closer = jest.fn();
    const off = registerSocketCloser(closer);
    mockedLogout.mockRejectedValue(new Error("offline"));
    const { result } = await mount();

    let outcome: { ok: boolean; error?: unknown } | undefined;
    await act(async () => {
      outcome = await result.current.logout();
    });
    off();

    expect(closer).toHaveBeenCalledTimes(1);
    expect(outcome?.ok).toBe(false);
    expect(outcome?.error).toBeInstanceOf(Error);
    expect(assignedLocations).toEqual([]);
  });

  it("logout_should_ReturnNotOk_When_ServerRefuses", async () => {
    mockedLogout.mockResolvedValue(false);
    const { result } = await mount();

    let outcome: { ok: boolean } | undefined;
    await act(async () => {
      outcome = await result.current.logout();
    });

    expect(outcome?.ok).toBe(false);
    expect(assignedLocations).toEqual([]);
  });

  it("logout_should_NotRunExpiredHandler_When_SigningOutRefreshesStatus", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    mockedLogout.mockResolvedValue(true);
    const { result } = await mount();
    mockedStatus.mockResolvedValue({ auth_enabled: true, has_credentials: false, authenticated: false, setup_active: false });

    await act(async () => {
      await result.current.logout();
      await result.current.refresh();
    });

    expect(handler).not.toHaveBeenCalled();
    off();
  });
});

import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { getAuthStatus } from "@/lib/auth/passkey";
import { AuthProvider, useAuth } from "../AuthContext";

jest.mock("@/lib/auth/passkey", () => ({ ...jest.requireActual("@/lib/auth/passkey"), getAuthStatus: jest.fn(), logout: jest.fn() }));
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));

const mockedStatus = getAuthStatus as jest.MockedFunction<typeof getAuthStatus>;
const STATUS = { auth_enabled: true, has_credentials: false, authenticated: true, setup_active: false };
const wrapper = ({ children }: { children: ReactNode }) => <AuthProvider>{children}</AuthProvider>;

describe("AuthProvider status fetches", () => {
  it("authProvider_should_ShareOneRequest_When_RefetchesOverlap", async () => {
    let finish: (v: typeof STATUS) => void = () => undefined;
    mockedStatus.mockReset().mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    const { result } = renderHook(() => useAuth(), { wrapper });

    let results: Array<boolean | undefined> = [];
    await act(async () => {
      const both = Promise.all([result.current.refresh(), result.current.refresh()]);
      finish(STATUS);
      results = await both;
    });

    expect(mockedStatus).toHaveBeenCalledTimes(1);
    expect(results).toEqual([true, true]);

    mockedStatus.mockResolvedValue(STATUS);
    await act(async () => {
      await result.current.refresh();
    });
    expect(mockedStatus).toHaveBeenCalledTimes(2);
  });

  it("authProvider_should_ReturnNewerResult_When_FreshRefreshFollowsStaleInFlightFetch", async () => {
    const resolvers: Array<(v: typeof STATUS) => void> = [];
    mockedStatus.mockReset().mockImplementation(() => new Promise((resolve) => { resolvers.push(resolve); }));
    const { result } = renderHook(() => useAuth(), { wrapper });
    // The mount fetch started before the cookie was set and will answer "signed out".
    let fresh: Promise<boolean | undefined> = Promise.resolve(undefined);
    await act(async () => {
      fresh = result.current.refresh({ fresh: true });
      resolvers[0]({ ...STATUS, authenticated: false });
      await Promise.resolve();
    });
    await act(async () => {
      resolvers[1]({ ...STATUS, authenticated: true });
      await fresh;
    });

    expect(mockedStatus).toHaveBeenCalledTimes(2);
    expect(await fresh).toBe(true);
  });
});

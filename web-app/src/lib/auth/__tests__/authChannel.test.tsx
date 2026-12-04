import { act, render, screen } from "@testing-library/react";
import { markSessionAuthenticated } from "@/lib/auth/authEvents";
import { getAuthStatus, logout as doLogout } from "@/lib/auth/passkey";
import { AuthProvider, useAuth } from "@/lib/contexts/AuthContext";

jest.mock("@/lib/auth/passkey", () => ({
  ...jest.requireActual("@/lib/auth/passkey"),
  getAuthStatus: jest.fn(),
  logout: jest.fn(),
}));
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));

const mockedStatus = getAuthStatus as jest.MockedFunction<typeof getAuthStatus>;
const mockedLogout = doLogout as jest.MockedFunction<typeof doLogout>;
const SIGNED_IN = { auth_enabled: true, has_credentials: false, authenticated: true, setup_active: false };

/** Delivers a message to every other open channel of the same name, like the real API. */
class FakeBroadcastChannel {
  static open = new Set<FakeBroadcastChannel>();
  private listeners: Array<(e: MessageEvent) => void> = [];
  closed = false;
  constructor(readonly name: string) {
    FakeBroadcastChannel.open.add(this);
  }
  addEventListener(_type: string, fn: (e: MessageEvent) => void) {
    this.listeners.push(fn);
  }
  postMessage(data: unknown) {
    for (const other of FakeBroadcastChannel.open) {
      if (other !== this && other.name === this.name) other.listeners.forEach((fn) => fn({ data } as MessageEvent));
    }
  }
  close() {
    this.closed = true;
    FakeBroadcastChannel.open.delete(this);
  }
}

function Tab({ id }: { id: string }) {
  const { authenticated, logout } = useAuth();
  return (
    <>
      <output data-testid={`state-${id}`}>{authenticated ? "in" : "out"}</output>
      <button type="button" onClick={() => void logout()}>{/* analytics-exempt */}{`sign out ${id}`}</button>
    </>
  );
}

const original = globalThis.BroadcastChannel;
afterEach(() => {
  globalThis.BroadcastChannel = original;
  FakeBroadcastChannel.open.clear();
});
beforeEach(() => {
  mockedStatus.mockReset().mockResolvedValue(SIGNED_IN);
  mockedLogout.mockReset().mockResolvedValue(true);
  markSessionAuthenticated();
});

describe("AuthProvider cross-tab hint", () => {
  it("AuthProvider_should_RefetchOnce_When_OtherTabBroadcastsSignOut", async () => {
    globalThis.BroadcastChannel = FakeBroadcastChannel as unknown as typeof BroadcastChannel;
    render(<><AuthProvider><Tab id="a" /></AuthProvider><AuthProvider><Tab id="b" /></AuthProvider></>);
    await act(async () => undefined);
    expect(screen.getByTestId("state-b")).toHaveTextContent("in");
    mockedStatus.mockClear();
    mockedStatus.mockResolvedValue({ ...SIGNED_IN, authenticated: false });

    await act(async () => {
      screen.getByRole("button", { name: "sign out a" }).click();
    });

    // Tab A only revokes and navigates; the single refetch is tab B's reaction to the hint.
    expect(mockedLogout).toHaveBeenCalledTimes(1);
    expect(mockedStatus).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("state-b")).toHaveTextContent("out");
  });

  it("AuthProvider_should_NotThrow_When_BroadcastChannelUndefined", async () => {
    // @ts-expect-error simulating a browser without BroadcastChannel
    delete globalThis.BroadcastChannel;
    const view = render(<AuthProvider><Tab id="a" /></AuthProvider>);
    await act(async () => undefined);

    expect(() => view.unmount()).not.toThrow();
  });

  it("AuthProvider_should_CloseChannel_When_Unmounted", async () => {
    globalThis.BroadcastChannel = FakeBroadcastChannel as unknown as typeof BroadcastChannel;
    const second = render(<AuthProvider><Tab id="a" /></AuthProvider>);
    await act(async () => undefined);
    expect(FakeBroadcastChannel.open.size).toBe(1);
    second.unmount();
    expect(FakeBroadcastChannel.open.size).toBe(0);
  });
});

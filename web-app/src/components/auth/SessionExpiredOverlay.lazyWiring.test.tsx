import { act, render, screen, waitFor } from "@testing-library/react";
import { markSessionAuthenticated } from "@/lib/auth/authEvents";
import { getAuthStatus, type AuthStatus } from "@/lib/auth/passkey";
import { AuthProvider } from "@/lib/contexts/AuthContext";
import { SessionExpiredOverlay } from "./SessionExpiredOverlay";

// The dialog chunk fails to load, the way a dropped connection or a proxy login page behaves for a lazy import.
jest.mock("./SessionExpiredDialog", () => {
  throw new Error("Loading chunk 42 failed.");
});
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/auth/passkey", () => ({
  ...jest.requireActual("@/lib/auth/passkey"),
  getAuthStatus: jest.fn(),
  logout: jest.fn(),
}));

const mockedStatus = getAuthStatus as jest.MockedFunction<typeof getAuthStatus>;
const base: AuthStatus = { auth_enabled: true, has_credentials: false, authenticated: true, setup_active: false };

function Page() {
  return (
    <AuthProvider>
      <main data-testid="page">
        <input aria-label="Omnibar" defaultValue="fix login bug" />
      </main>
      <SessionExpiredOverlay />
    </AuthProvider>
  );
}

describe("SessionExpiredOverlay with the real lazy wiring", () => {
  let consoleError: jest.SpyInstance;
  beforeAll(async () => {
    await Promise.all([import("@/lib/auth/ExpiryWatcher"), import("@/lib/auth/SessionClockDriver")]);
  });
  beforeEach(() => {
    jest.useFakeTimers({ now: new Date("2026-11-30T12:00:00Z") });
    consoleError = jest.spyOn(console, "error").mockImplementation(() => undefined);
    markSessionAuthenticated();
    mockedStatus.mockReset();
    window.history.pushState({}, "", "/sessions/abc");
  });
  afterEach(() => {
    consoleError.mockRestore();
    jest.useRealTimers();
  });

  it("SessionExpiredOverlay_should_ShowSignInBarAndKeepPage_When_DialogChunkFails", async () => {
    mockedStatus.mockResolvedValueOnce({ ...base, expires_in_seconds: 5 });
    render(<Page />);
    await act(async () => undefined);
    mockedStatus.mockResolvedValue({ ...base, authenticated: false });

    // The expiry handler locks the page in the same tick, before any chunk could have arrived.
    await act(async () => void jest.advanceTimersByTime(6000));

    const bar = await screen.findByTestId("session-ended-fallback");
    await waitFor(() => expect(screen.getByTestId("page")).not.toHaveAttribute("inert"));
    expect(bar).toHaveTextContent("Session ended.");
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/login?reason=expired&next=%2Fsessions%2Fabc");
    expect(screen.getByLabelText("Omnibar")).toHaveValue("fix login bug");
    expect(screen.queryByRole("alertdialog")).toBeNull();
    // A live alert, and focus moves to the link because the page behind it is inert.
    expect(bar).toHaveAttribute("role", "alert");
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveFocus();
    expect(consoleError).toHaveBeenCalledWith(expect.stringContaining("dialog chunk failed"), expect.any(Error));
  });
});

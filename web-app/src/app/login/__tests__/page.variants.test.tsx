/**
 * @jest-environment-options {"url": "https://app.example.test/login"}
 */
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { reauthReload } from "@/lib/auth/authEvents";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import LoginPage from "../page";
import { tokenModeAuth } from "./loginTestHarness";

const mockReplace = jest.fn();
let mockAuth: AuthContextValue;
let mockSearch = "";

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ replace: mockReplace, push: jest.fn() }),
  useSearchParams: () => new URLSearchParams(mockSearch),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => undefined }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({ loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

const INVALID_CODE =
  "That link expired or was already used. Links last 60 seconds and work once. Run the command again to get a new one.";

beforeEach(() => {
  mockReplace.mockClear();
  mockSearch = "";
  mockAuth = tokenModeAuth();
  window.localStorage.clear();
});

describe("login page variants", () => {
  it("LoginPage_should_ShowExpiredHeadline_When_ReasonExpired", () => {
    mockSearch = "reason=expired";

    render(<LoginPage />);

    expect(screen.getByRole("heading", { level: 1, name: "Your session ended. Sign in again." })).toBeInTheDocument();
    expect(screen.getByText("Stapler Squad sessions last 12 hours.")).toBeInTheDocument();
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("LoginPage_should_ShowSignedOutNotice_When_ReasonSignedOut", () => {
    mockSearch = "reason=signed_out";

    render(<LoginPage />);

    const notice = screen.getByText("You signed out. This ends the Stapler Squad session only; your workspace sign-in is unchanged.");
    expect(notice.closest("[role=status]")).not.toBeNull();
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Sign in to Stapler Squad");
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
  });

  it.each(["invalid_code", "expired_code", "rate_limited"])(
    "LoginPage_should_ShowLinkExpiredAlert_When_ErrorInvalidCodeOrRateLimited %s",
    (error) => {
      mockSearch = `error=${error}&retry_after=30`;

      render(<LoginPage />);

      expect(screen.getByRole("alert")).toHaveTextContent(INVALID_CODE);
      expect(screen.getByTestId("signin-command")).toBeInTheDocument();
    },
  );

  it("LoginPage_should_ShowReloadAndRetry_When_StatusReturnsProxyHtml", async () => {
    mockAuth = tokenModeAuth({ loadState: "error", errorKind: "html" });
    const reload = jest.spyOn(reauthReload, "reload").mockImplementation(() => undefined);
    render(<LoginPage />);

    expect(screen.getByRole("heading", { level: 1, name: "Your workspace sign-in may have expired" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.queryByTestId("signin-command")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Reload page" }));

    expect(reload).toHaveBeenCalledTimes(1);
    reload.mockRestore();
  });

  it.each(["network", "non-ok"] as const)("LoginPage_should_ShowUnreachablePanelAndNeverNavigate_When_LoadStateError %s", async (errorKind) => {
    mockAuth = tokenModeAuth({ loadState: "error", errorKind, authEnabled: false });

    render(<LoginPage />);

    expect(screen.getByRole("heading", { name: "Can't reach the server" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
    expect(screen.queryByTestId("signin-command")).toBeNull();
    expect(screen.queryByRole("button", { name: /passkey/i })).toBeNull();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("ux17_should_ReplacePanelOnSuccessAndReannounceOnFailure_When_RetryPressed", async () => {
    mockAuth = tokenModeAuth({ loadState: "error", errorKind: "network" });
    const view = render(<LoginPage />);
    expect(screen.getByRole("alert")).toHaveTextContent("Stapler Squad isn't responding");
    (mockAuth.refresh as jest.Mock).mockResolvedValueOnce(undefined);

    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(screen.getByRole("alert")).toHaveTextContent("Still can't reach the server");

    (mockAuth.refresh as jest.Mock).mockImplementationOnce(async () => {
      mockAuth = tokenModeAuth();
      view.rerender(<LoginPage />);
    });
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(screen.queryByRole("heading", { name: "Can't reach the server" })).toBeNull();
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
  });

  it("ux22_should_ChangeTextAfter8sWithoutNavigating_When_StatusPending", () => {
    jest.useFakeTimers();
    try {
      mockAuth = tokenModeAuth({ loading: true, loadState: "loading" });
      render(<LoginPage />);
      expect(screen.getByRole("status")).toHaveTextContent("Checking auth status...");

      act(() => {
        jest.advanceTimersByTime(8000);
      });

      expect(screen.getByRole("status")).toHaveTextContent("Still checking. The server is slow to respond.");
      expect(mockReplace).not.toHaveBeenCalled();
    } finally {
      jest.useRealTimers();
    }
  });

  it("ux23_should_ReplaceExactlyOnce_When_NotEnabledOrAuthenticated", () => {
    mockAuth = tokenModeAuth({ authEnabled: false });
    const view = render(<LoginPage />);
    view.rerender(<LoginPage />);

    expect(mockReplace).toHaveBeenCalledTimes(1);
    expect(mockReplace).toHaveBeenCalledWith("/");
  });
});

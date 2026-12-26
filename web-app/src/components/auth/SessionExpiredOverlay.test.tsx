import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { markSessionAuthenticated, reauthReload, runSessionExpired } from "@/lib/auth/authEvents";
import { WORKSPACE_LABEL_KEY } from "@/lib/auth/signInCommand";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { assignedLocations } from "@/lib/nav/impl.memory";
import { axeViolations } from "@/test-utils/axeCheck";
import { SessionExpiredOverlay } from "./SessionExpiredOverlay";
import { signedInAuth } from "./authTestSupport";

let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));

const fallback = jest.fn();
let reload: jest.SpyInstance;

function Page() {
  return (
    <>
      <main data-testid="page">
        <input aria-label="Omnibar" defaultValue="fix login bug" />
      </main>
      <SessionExpiredOverlay />
    </>
  );
}

/** Opens the overlay the way the interceptor does; each call uses a distinct `next` so authEvents does not dedupe. */
let expiryCount = 0;
function expire() {
  act(() => {
    runSessionExpired("expired", `/sessions/abc?n=${expiryCount++}`, fallback);
  });
}
const dialog = () => screen.getByRole("alertdialog");

// Warm the lazy chunks so no test depends on a cold import finishing inside a findBy timeout.
beforeAll(async () => {
  await Promise.all([import("./SessionExpiredDialog"), import("./SignInCommand")]);
});

beforeEach(() => {
  markSessionAuthenticated();
  fallback.mockClear();
  assignedLocations.length = 0;
  mockAuth = signedInAuth({ authenticated: false, expiresInSeconds: undefined });
  window.localStorage.clear();
  window.history.pushState({}, "", "/sessions/abc");
  reload = jest.spyOn(reauthReload, "reload").mockImplementation(() => undefined);
});
afterEach(() => reload.mockRestore());

describe("SessionExpiredOverlay", () => {
  it("SessionExpiredOverlay_should_OpenAndKeepDraft_When_401OnInteractivePage", async () => {
    render(<Page />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByTestId("page")).not.toHaveAttribute("inert");

    expire();

    expect(await screen.findByRole("alertdialog")).toHaveAccessibleName(/^Your session ended at \d/);
    expect(dialog()).toHaveAttribute("aria-modal", "true");
    expect(screen.getByRole("heading", { level: 2 })).toHaveFocus();
    expect(screen.getByLabelText("Omnibar")).toHaveValue("fix login bug");
    expect(await screen.findByTestId("overlay-command")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check again" })).toBeInTheDocument();
    expect(fallback).not.toHaveBeenCalled();
    expect(assignedLocations).toEqual([]);
    expect(window.location.pathname).toBe("/sessions/abc");
    expect(screen.getByTestId("page")).toHaveAttribute("inert");
  });

  it("SessionExpiredOverlay_should_OpenOnce_When_ConfirmedClockExpiryOnWsOnlyPage", () => {
    render(<Page />);

    expire();
    expire();
    expire();

    expect(screen.getAllByRole("alertdialog")).toHaveLength(1);
  });

  it("SessionExpiredOverlay_should_ShowProxyVariantWithoutCommand_When_StatusReturnsHtml", () => {
    mockAuth = signedInAuth({ authenticated: false, loadState: "error", errorKind: "html" });
    render(<Page />);

    expire();

    expect(dialog()).toHaveAccessibleName("Your workspace sign-in expired");
    expect(dialog()).toHaveTextContent("Reloading discards anything you have not sent. Copy it first, then reload.");
    expect(screen.queryByTestId("overlay-command")).toBeNull();
    expect(screen.getByRole("button", { name: "Reload page" })).toBeInTheDocument();
  });

  it("SessionExpiredOverlay_should_ReloadOnce_When_CheckReturnsAuthenticated", async () => {
    (mockAuth.refresh as jest.Mock).mockResolvedValue(true);
    render(<Page />);
    expire();

    await userEvent.click(screen.getByRole("button", { name: "Check again" }));
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });

    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("ux47_should_ReloadOnFocusCheck_When_AuthenticatedWithoutClick", async () => {
    (mockAuth.refresh as jest.Mock).mockResolvedValue(true);
    render(<Page />);
    expire();

    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });

    expect(reload).toHaveBeenCalledTimes(1);
  });

  it.each([
    [false, "Not signed in yet."],
    [undefined, "Can't reach the server"],
  ])("ux44_should_ShowCheckResult_When_RefreshResolves %s", async (result, text) => {
    (mockAuth.refresh as jest.Mock).mockResolvedValue(result);
    render(<Page />);
    expire();

    await userEvent.click(screen.getByRole("button", { name: "Check again" }));

    expect(screen.getByTestId("overlay-check-status")).toHaveTextContent(text);
    expect(screen.getByRole("button", { name: "Check again" })).toHaveAttribute("aria-disabled", "false");
    expect(reload).not.toHaveBeenCalled();
  });

  it("SessionExpiredOverlay_should_CollapseToBarAndReopen_When_KeepLookingOrEscape", async () => {
    render(<Page />);
    const omnibar = screen.getByLabelText("Omnibar");
    omnibar.focus();
    expire();

    await userEvent.click(screen.getByRole("button", { name: "Keep looking at the page" }));

    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByTestId("page")).not.toHaveAttribute("inert");
    expect(screen.getByTestId("session-expired-bar")).toHaveTextContent("Session ended.");
    expect(screen.getByLabelText("Omnibar")).toHaveValue("fix login bug");
    expect(omnibar).toHaveFocus();

    await userEvent.click(screen.getByRole("button", { name: "Sign in again" }));

    expect(screen.getByRole("heading", { level: 2 })).toHaveFocus();
    expect(screen.getByTestId("page")).toHaveAttribute("inert");
    fireEvent.keyDown(dialog(), { key: "Escape" });
    expect(screen.getByTestId("session-expired-bar")).toBeInTheDocument();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("ux46_should_TrapTabAndWrapBothWays_When_OverlayOpen", async () => {
    window.localStorage.setItem(WORKSPACE_LABEL_KEY, "ws1");
    const user = userEvent.setup();
    render(<Page />);
    expire();
    expect(screen.getByRole("heading", { level: 2 })).toHaveFocus();
    const order = [
      screen.getByTestId("overlay-command"),
      screen.getByRole("button", { name: "Copy command" }),
      screen.getByRole("button", { name: "Check again" }),
      screen.getByRole("button", { name: "Go to sign-in page" }),
      screen.getByRole("button", { name: "Keep looking at the page" }),
    ];

    for (const stop of order) {
      await user.tab();
      expect(stop).toHaveFocus();
    }
    await user.tab();
    expect(order[0]).toHaveFocus();
    await user.tab({ shift: true });
    expect(order[order.length - 1]).toHaveFocus();
  });

  it("ux50_should_AssignLoginWithReasonExpiredAndNext_When_GoToSignInPressed", async () => {
    render(<Page />);
    expire();

    await userEvent.click(screen.getByRole("button", { name: "Go to sign-in page" }));

    expect(assignedLocations).toEqual(["/login?reason=expired&next=%2Fsessions%2Fabc"]);
  });

  it("ux64_should_ReportZeroAxeViolations_When_OverlayOpen", async () => {
    const { container } = render(<Page />);
    expire();

    expect(await axeViolations(container)).toEqual([]);
  });
});

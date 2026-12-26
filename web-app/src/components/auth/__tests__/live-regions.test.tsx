/**
 * @jest-environment-options {"url": "https://app.example.test/login"}
 */
import { act, fireEvent, render, screen } from "@testing-library/react";
import { markSessionAuthenticated, runSessionExpired } from "@/lib/auth/authEvents";
import { renderWithNav } from "@/lib/nav/testing";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import LoginPage from "@/app/login/page";
import { tokenModeAuth } from "@/app/login/__tests__/loginTestHarness";
import { AuthIndicator } from "@/components/layout/AuthIndicator";
import { ExpiryBanner } from "../ExpiryBanner";
import { SessionExpiredOverlay } from "../SessionExpiredOverlay";
import { WithClock, signedInAuth } from "../authTestSupport";

let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => undefined }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({ loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

const LIVE = "[aria-live], [role=status], [role=alert], [role=log]";
const regionIds = () => Array.from(document.querySelectorAll(LIVE)).map((el) => el.getAttribute("data-testid") ?? el.id).sort();

// Warm the lazy chunks so no test depends on a cold import finishing inside a findBy timeout.
beforeAll(async () => {
  await Promise.all([import("../SessionExpiredDialog"), import("../SignInCommand")]);
});

beforeEach(() => {
  markSessionAuthenticated();
  window.localStorage.clear();
});

describe("live region inventory (UX-67, Jest half)", () => {
  it("ux67_should_HaveOnlyListedLiveRegionsAndNoTickingText_When_12MinutePass", async () => {
    jest.useFakeTimers();
    try {
      mockAuth = signedInAuth({ expiresInSeconds: 700 });
      render(
        <WithClock auth={mockAuth}>
          <ExpiryBanner />
        </WithClock>,
      );
      expect(regionIds()).toEqual(["expiry-announcer"]);
      const announcements: string[] = [];
      const announcer = screen.getByTestId("expiry-announcer");

      for (let minute = 0; minute < 12; minute += 1) {
        act(() => {
          jest.advanceTimersByTime(60_000);
        });
        const text = announcer.textContent ?? "";
        if (text !== "" && announcements[announcements.length - 1] !== text) announcements.push(text);
      }

      expect(announcements).toEqual(["Session ends in 10 minutes", "Session ends in 2 minutes"]);
      fireEvent.click(screen.getByRole("button", { name: "Show sign-in command" }));
      await screen.findByTestId("copy-status");
      expect(regionIds()).toEqual(["copy-status", "expiry-announcer"]);
      expect(screen.getByTestId("copy-status")).toBeEmptyDOMElement();
    } finally {
      jest.useRealTimers();
    }
  });

  it("ux67_should_ListLoginAndOverlayRegions_When_EachSurfaceRenders", async () => {
    mockAuth = tokenModeAuth();
    const login = renderWithNav(<LoginPage />);
    expect(regionIds()).toEqual(["check-status", "copy-status"]);
    login.unmount();

    mockAuth = signedInAuth({ authenticated: false, expiresInSeconds: undefined });
    render(<SessionExpiredOverlay />);
    act(() => {
      runSessionExpired("expired", "/x", jest.fn());
    });
    await screen.findByTestId("overlay-command");
    expect(regionIds()).toEqual(["copy-status", "overlay-check-status"]);
  });

  it("ux67_should_ShowSignOutFailureAlertOnlyAfterFailure_When_ChipMenuOpen", async () => {
    mockAuth = signedInAuth();
    (mockAuth.logout as jest.Mock).mockResolvedValue({ ok: false });
    render(
      <WithClock auth={mockAuth}>
        <AuthIndicator />
      </WithClock>,
    );
    fireEvent.click(screen.getByRole("button", { name: /Open account menu/ }));
    expect(regionIds()).toEqual([]);

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    });

    expect(regionIds()).toEqual(["auth-signout-error"]);
  });
});

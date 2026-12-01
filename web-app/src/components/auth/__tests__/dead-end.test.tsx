/**
 * @jest-environment-options {"url": "https://app.example.test/sessions/abc"}
 */
import { act, fireEvent, render, screen } from "@testing-library/react";
import { markSessionAuthenticated, reauthReload, runSessionExpired } from "@/lib/auth/authEvents";
import { assignedLocations } from "@/lib/nav/impl.memory";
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

let reload: jest.SpyInstance;

function expire() {
  act(() => {
    runSessionExpired("expired", "/sessions/abc", jest.fn());
  });
}

/** The dialog and its sign-in command are lazy chunks: wait for them. */
async function expireAndLoad(command = true) {
  expire();
  await screen.findByRole("alertdialog");
  if (command) await screen.findByTestId("overlay-command");
}

function advance(seconds: number) {
  act(() => {
    jest.advanceTimersByTime(seconds * 1000);
  });
}

/** Buttons and links a user can activate; copy is excluded because it is not a way out of the state. */
function enabledActions(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>("button, a[href]")).filter(
    (el) => !el.hasAttribute("disabled") && el.getAttribute("aria-disabled") !== "true" && el.textContent !== "Copy command",
  );
}

function observable() {
  return JSON.stringify({
    html: document.body.innerHTML,
    assigned: assignedLocations.length,
    reloads: reload.mock.calls.length,
    refreshes: (mockAuth.refresh as jest.Mock).mock.calls.length,
    logouts: (mockAuth.logout as jest.Mock).mock.calls.length,
  });
}

interface DeadEndCase {
  name: string;
  render: () => void | Promise<void>;
  timers?: boolean;
}

const cases: DeadEndCase[] = [
  { name: "S2 first visit", render: () => { mockAuth = tokenModeAuth(); renderWithNav(<LoginPage />, { initialEntries: ["/login"] }); } },
  { name: "S2 signed out", render: () => { mockAuth = tokenModeAuth(); renderWithNav(<LoginPage />, { initialEntries: ["/login?reason=signed_out"] }); } },
  { name: "S2 expired", render: () => { mockAuth = tokenModeAuth(); renderWithNav(<LoginPage />, { initialEntries: ["/login?reason=expired"] }); } },
  { name: "S2 invalid code", render: () => { mockAuth = tokenModeAuth(); renderWithNav(<LoginPage />, { initialEntries: ["/login?error=invalid_code"] }); } },
  { name: "S2 server unreachable", render: () => { mockAuth = tokenModeAuth({ loadState: "error", errorKind: "network" }); renderWithNav(<LoginPage />, { initialEntries: ["/login"] }); } },
  { name: "S2 proxy HTML", render: () => { mockAuth = tokenModeAuth({ loadState: "error", errorKind: "html" }); renderWithNav(<LoginPage />, { initialEntries: ["/login"] }); } },
  {
    name: "S7 banner at 10 minutes",
    timers: true,
    render: () => {
      mockAuth = signedInAuth({ expiresInSeconds: 700 });
      render(<WithClock auth={mockAuth}><ExpiryBanner /></WithClock>);
      advance(100);
    },
  },
  {
    name: "S7 banner at 2 minutes",
    timers: true,
    render: () => {
      mockAuth = signedInAuth({ expiresInSeconds: 130 });
      render(<WithClock auth={mockAuth}><ExpiryBanner /></WithClock>);
      advance(10);
    },
  },
  { name: "S8 overlay", render: async () => { mockAuth = signedInAuth({ authenticated: false }); render(<SessionExpiredOverlay />); await expireAndLoad(); } },
  { name: "S8 proxy overlay", render: async () => { mockAuth = signedInAuth({ authenticated: false, loadState: "error", errorKind: "html" }); render(<SessionExpiredOverlay />); await expireAndLoad(false); } },
  {
    name: "S8 collapsed bar",
    render: async () => {
      mockAuth = signedInAuth({ authenticated: false });
      render(<SessionExpiredOverlay />);
      await expireAndLoad(false);
      fireEvent.click(screen.getByRole("button", { name: "Keep looking at the page" }));
    },
  },
  {
    name: "S9 sign-out failure",
    render: () => {
      mockAuth = signedInAuth();
      (mockAuth.logout as jest.Mock).mockResolvedValue({ ok: false });
      render(<WithClock auth={mockAuth}><AuthIndicator /></WithClock>);
      fireEvent.click(screen.getByRole("button", { name: /Open account menu/ }));
    },
  },
];

// Warm the lazy chunks so no test depends on a cold import finishing inside a findBy timeout.
beforeAll(async () => {
  await Promise.all([import("../SessionExpiredDialog"), import("../SignInCommand")]);
});

beforeEach(() => {
  markSessionAuthenticated();
  assignedLocations.length = 0;
  window.localStorage.clear();
  reload = jest.spyOn(reauthReload, "reload").mockImplementation(() => undefined);
});
afterEach(() => {
  reload.mockRestore();
  jest.useRealTimers();
});

describe("no dead ends (UX-69)", () => {
  it.each(cases)("ux69_should_ExposeEnabledActionThatChangesStateOrNavigates_When_EachStateRendered $name", async ({ render: renderState, timers }) => {
    if (timers) jest.useFakeTimers();
    await renderState();
    const before = observable();
    const actions = enabledActions();
    expect(actions.length).toBeGreaterThan(0);

    let changed = false;
    for (const action of actions) {
      await act(async () => {
        fireEvent.click(action);
      });
      if (observable() !== before) {
        changed = true;
        break;
      }
    }

    expect(changed).toBe(true);
  });
});

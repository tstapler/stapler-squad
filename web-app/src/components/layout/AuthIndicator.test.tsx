import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as fs from "fs";
import * as path from "path";
import { SessionClockProvider } from "@/lib/auth/SessionClockContext";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { makeAuthContextValue } from "@/test-utils/authContextMock";
import { axeViolations } from "@/test-utils/axeCheck";
import { AuthIndicator } from "./AuthIndicator";

let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));

const NAME_42 = "Signed in with sign-in link, expires in 42 minutes. Open account menu";
const timeFormat = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });

function signedIn(overrides: Partial<AuthContextValue> = {}): AuthContextValue {
  return makeAuthContextValue({
    authEnabled: true,
    authenticated: true,
    hasLoaded: true,
    method: "local_code",
    expiresInSeconds: 2520,
    ...overrides,
  });
}

function Harness() {
  return (
    <SessionClockProvider expiresInSeconds={mockAuth.expiresInSeconds} anchorKey={1} confirm={async () => true}>
      <AuthIndicator />
    </SessionClockProvider>
  );
}

const chip = () => screen.getByRole("button", { name: /Open account menu/ });

// Warm the lazy chunks so no test depends on a cold import finishing inside a timeout.
beforeAll(async () => {
  await Promise.all([import("@/components/auth/SignInCommand"), import("@/lib/auth/SessionClockDriver")]);
});

beforeEach(() => {
  mockAuth = signedIn();
  window.localStorage.clear();
});

describe("AuthIndicator chip", () => {
  it("AuthIndicator_should_ShowMethodAndCoarseTimeWithAccessibleName_When_LocalCodeSession", () => {
    render(<Harness />);

    const button = screen.getByRole("button", { name: NAME_42 });
    expect(button).toHaveAttribute("aria-expanded", "false");
    expect(button.getAttribute("aria-controls")).toBeTruthy();
    expect(document.getElementById(button.getAttribute("aria-controls") ?? "")).toHaveAttribute("aria-label", "Session");
    expect(button).not.toHaveAttribute("aria-haspopup");
    expect(button).toHaveTextContent("42m");
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("AuthIndicator_should_RenderNothing_When_AuthDisabledOrNotReady", () => {
    mockAuth = signedIn({ authEnabled: false });
    const { container, rerender } = render(<Harness />);
    expect(container).toBeEmptyDOMElement();

    mockAuth = signedIn({ authenticated: false });
    rerender(<Harness />);
    expect(container).toBeEmptyDOMElement();

    mockAuth = signedIn({ loading: true, loadState: "loading", hasLoaded: false });
    rerender(<Harness />);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByTestId("auth-chip-placeholder")).toHaveAttribute("aria-hidden", "true");
  });

  it("AuthIndicator_should_ShowSignedInWithoutCountdown_When_Over48hOrTokenMethod", () => {
    mockAuth = signedIn({ expiresInSeconds: 72 * 3600 });
    const { rerender } = render(<Harness />);
    expect(screen.getByRole("button", { name: "Signed in with sign-in link. Open account menu" })).toHaveTextContent(/^Signed in$/);

    mockAuth = signedIn({ method: "token", expiresInSeconds: undefined });
    rerender(<Harness />);
    expect(screen.getByRole("button", { name: "Signed in with API token. Open account menu" })).toHaveTextContent(/^Signed in$/);
  });

  it("ux29_should_ShowNineMinutesIconAndExpiresSoonLabel_When_540s", () => {
    mockAuth = signedIn({ expiresInSeconds: 540 });

    render(<Harness />);

    expect(chip()).toHaveTextContent("9m");
    expect(chip()).toHaveTextContent("Expires soon");
    expect(chip().className).toContain("chipWarning");
    expect(chip().querySelector("svg")).not.toBeNull();
  });

  it("AuthIndicator_should_KeepLastKnownTime_When_RefreshFails", () => {
    const { rerender } = render(<Harness />);

    mockAuth = signedIn({ loadState: "error", errorKind: "network" });
    rerender(<Harness />);

    expect(chip()).toHaveTextContent("42m");
    expect(chip()).toHaveAccessibleName(`${NAME_42}, connection check failed, showing last known time`);
    fireEvent.click(chip());
    expect(screen.getByText("Couldn't refresh. Showing the last known time.")).toBeVisible();

    mockAuth = signedIn();
    rerender(<Harness />);

    expect(chip()).toHaveAccessibleName(NAME_42);
    expect(screen.queryByText("Couldn't refresh. Showing the last known time.")).toBeNull();
  });

  it("AuthIndicator_should_ShowSignedOutWithWarningIcon_When_ClockReachesZero", () => {
    mockAuth = signedIn({ expiresInSeconds: 0 });

    render(<Harness />);

    expect(chip()).toHaveTextContent("Signed out");
    expect(chip()).not.toHaveTextContent("Expires soon");
    expect(chip()).toHaveAccessibleName("Signed out. Open account menu");
    expect(chip().className).toContain("chipWarning");
  });

  it("ux30_should_NotMutateWithin59sAndHaveNoAriaLiveAncestor_When_FakeTimers", () => {
    // Pinned away from midnight, where the expiry text legitimately drops its weekday.
    jest.useFakeTimers({ now: new Date(2026, 0, 14, 12, 0, 0) });
    try {
      const { container } = render(<Harness />);
      expect(chip().closest("[aria-live], [role=status], [role=alert], [role=log]")).toBeNull();
      const records: MutationRecord[] = [];
      const observer = new MutationObserver((r) => records.push(...r));
      observer.observe(container, { subtree: true, childList: true, characterData: true, attributes: true });

      act(() => {
        jest.advanceTimersByTime(59_000);
      });
      records.push(...observer.takeRecords());

      expect(records).toHaveLength(0);
    } finally {
      jest.useRealTimers();
    }
  });
});

describe("AuthIndicator menu", () => {
  it("ux27_should_ToggleWithEnterSpaceTabInDomOrderAndRestoreFocusOnEscape_When_Keyboard", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    chip().focus();

    await user.keyboard("{Enter}");
    expect(chip()).toHaveAttribute("aria-expanded", "true");
    expect(chip()).toHaveFocus();
    expect(screen.getByRole("group", { name: "Session" })).toBeVisible();
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.queryByRole("menuitem")).toBeNull();

    await user.keyboard("{Enter}");
    expect(chip()).toHaveAttribute("aria-expanded", "false");
    await user.keyboard(" ");
    expect(chip()).toHaveAttribute("aria-expanded", "true");

    await user.tab();
    expect(screen.getByRole("link", { name: "Account" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("button", { name: "Sign out" })).toHaveFocus();

    await user.keyboard("{Escape}");
    expect(chip()).toHaveAttribute("aria-expanded", "false");
    expect(chip()).toHaveFocus();
  });

  it("ux27_should_CloseOnFocusLeavingAndOutsideClick_When_Open", async () => {
    const user = userEvent.setup();
    render(
      <>
        <Harness />
        <button type="button">elsewhere</button>
      </>,
    );
    await user.click(chip());
    expect(chip()).toHaveAttribute("aria-expanded", "true");

    await user.tab();
    await user.tab();
    await user.tab();
    expect(screen.getByRole("button", { name: "elsewhere" })).toHaveFocus();
    expect(chip()).toHaveAttribute("aria-expanded", "false");

    await user.click(chip());
    expect(chip()).toHaveAttribute("aria-expanded", "true");
    fireEvent.mouseDown(document.body);
    expect(chip()).toHaveAttribute("aria-expanded", "false");
  });

  it("ux28_should_ShowMethodExpiryAccountSignOutInSessionGroup_When_PopoverOpen", () => {
    jest.useFakeTimers();
    try {
      jest.setSystemTime(new Date(2026, 10, 30, 18, 0, 0));
      render(<Harness />);

      fireEvent.click(chip());

      const group = screen.getByRole("group", { name: "Session" });
      expect(group).toHaveTextContent("Method: Sign-in link");
      expect(group).toHaveTextContent(`Expires ${timeFormat.format(new Date(2026, 10, 30, 18, 42))} (in 42 min)`);
      const items = Array.from(group.querySelectorAll("li > a, li > button")).map((n) => n.textContent);
      expect(items).toEqual(["Account", "Sign out"]);
    } finally {
      jest.useRealTimers();
    }
  });

  it("ux28_should_OfferSignInCommand_When_WithinTenMinutes", async () => {
    mockAuth = signedIn({ expiresInSeconds: 540 });
    render(<Harness />);
    fireEvent.click(chip());

    await userEvent.click(screen.getByRole("button", { name: "Session ends soon. Show sign-in command" }));

    expect(await screen.findByTestId("chip-command", {}, { timeout: 5000 })).toBeInTheDocument();
  });

  it("AuthIndicator_should_CallLogoutOnce_When_SignOutChosen", async () => {
    render(<Harness />);
    fireEvent.click(chip());

    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));

    expect(mockAuth.logout).toHaveBeenCalledTimes(1);
  });

  it("ux53_should_DisableItemAndSendOneRequest_When_DoubleActivated", async () => {
    let finish: (v: { ok: boolean }) => void = () => undefined;
    (mockAuth.logout as jest.Mock).mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    render(<Harness />);
    fireEvent.click(chip());
    const item = screen.getByRole("button", { name: "Sign out" });

    fireEvent.click(item);
    fireEvent.click(screen.getByRole("button", { name: "Signing out..." }));

    expect(mockAuth.logout).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Signing out..." })).toHaveAttribute("aria-disabled", "true");
    await act(async () => finish({ ok: true }));
  });

  it("AuthIndicator_should_ShowInlineAlertAndStayOpen_When_LogoutFails", async () => {
    (mockAuth.logout as jest.Mock).mockResolvedValue({ ok: false });
    render(<Harness />);
    fireEvent.click(chip());

    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Couldn't sign out. Check your connection and try again.");
    expect(alert).not.toHaveTextContent("clearing site data");
    expect(chip()).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "Sign out" })).toHaveAttribute("aria-disabled", "false");

    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));

    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Closing this tab and clearing site data also removes the cookie."));
  });

  it("ux65_should_DefineFocusVisibleOutline_When_StyleSourceRead", () => {
    const source = fs.readFileSync(path.join(__dirname, "AuthIndicator.css.ts"), "utf8");

    expect(source.match(/&:focus-visible/g)?.length).toBeGreaterThanOrEqual(2);
    expect(source).not.toMatch(/transition:|animation:/);
  });

  it("ux64_should_ReportZeroAxeViolations_When_MenuOpen", async () => {
    const { container } = render(<Harness />);
    fireEvent.click(chip());

    expect(await axeViolations(container)).toEqual([]);
  });
});

describe("AuthIndicator drawer variant", () => {
  function DrawerHarness({ compact = false }: { compact?: boolean }) {
    return (
      <SessionClockProvider expiresInSeconds={mockAuth.expiresInSeconds} anchorKey={1} confirm={async () => true}>
        <nav data-testid="drawer" style={{ overflow: "hidden" }}>
          <AuthIndicator variant="drawer" compact={compact} />
        </nav>
        <button type="button">elsewhere</button>
      </SessionClockProvider>
    );
  }

  it("AuthIndicator_should_PortalPanelToBody_When_DrawerVariant", () => {
    render(<DrawerHarness />);
    fireEvent.click(chip());
    const panel = screen.getByRole("group", { name: "Session" });
    expect(panel.parentElement).toBe(document.body);
    expect(panel).toBeVisible();
  });

  it("AuthIndicator_should_CloseAndReturnFocusToChip_When_EscapePressedWithFocusOnBody", () => {
    render(<DrawerHarness />);
    fireEvent.click(chip());
    (document.activeElement as HTMLElement | null)?.blur();
    expect(document.body).toHaveFocus();
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(chip()).toHaveAttribute("aria-expanded", "false");
    expect(chip()).toHaveFocus();
  });

  it("AuthIndicator_should_Close_When_MouseDownOutside", () => {
    render(<DrawerHarness />);
    fireEvent.click(chip());
    expect(chip()).toHaveAttribute("aria-expanded", "true");
    fireEvent.mouseDown(screen.getByRole("button", { name: "elsewhere" }));
    expect(chip()).toHaveAttribute("aria-expanded", "false");
  });

  it("AuthIndicator_should_StayOpen_When_MouseDownInsidePortaledPanel", () => {
    render(<DrawerHarness />);
    fireEvent.click(chip());
    fireEvent.mouseDown(screen.getByRole("group", { name: "Session" }));
    expect(chip()).toHaveAttribute("aria-expanded", "true");
  });

  it("AuthIndicator_should_TabChipToPanelAndBackAndOut_When_DrawerOpen", async () => {
    const user = userEvent.setup();
    mockAuth = signedIn({ expiresInSeconds: 540 });
    render(<DrawerHarness />);
    await user.click(chip());
    act(() => chip().focus());

    await user.tab();
    expect(screen.getByRole("button", { name: "Session ends soon. Show sign-in command" })).toHaveFocus();
    await user.tab({ shift: true });
    expect(chip()).toHaveFocus();

    await user.tab();
    await user.tab();
    expect(screen.getByRole("link", { name: "Account" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("button", { name: "Sign out" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("button", { name: "elsewhere" })).toHaveFocus();
    expect(chip()).toHaveAttribute("aria-expanded", "false");
  });

  it("AuthIndicator_should_SkipInertAndHiddenStops_When_TabbingOutOfDrawerPanel", async () => {
    const user = userEvent.setup();
    mockAuth = signedIn({ expiresInSeconds: 540 });
    render(
      <SessionClockProvider expiresInSeconds={mockAuth.expiresInSeconds} anchorKey={1} confirm={async () => true}>
        <nav>
          <AuthIndicator variant="drawer" />
        </nav>
        <div data-testid="inert-zone">
          <button type="button">inert stop</button>
        </div>
        <button type="button" style={{ visibility: "hidden" }}>
          invisible stop
        </button>
        <button type="button">real stop</button>
      </SessionClockProvider>,
    );
    screen.getByTestId("inert-zone").setAttribute("inert", "");
    await user.click(chip());
    act(() => chip().focus());

    await user.tab();
    await user.tab();
    await user.tab();
    await user.tab();

    expect(screen.getByRole("button", { name: "real stop" })).toHaveFocus();
    expect(chip()).toHaveAttribute("aria-expanded", "false");
  });

  it("AuthIndicator_should_ReturnFocusToChip_When_TabOutHasNoNextStop", async () => {
    const user = userEvent.setup();
    render(
      <SessionClockProvider expiresInSeconds={mockAuth.expiresInSeconds} anchorKey={1} confirm={async () => true}>
        <AuthIndicator variant="drawer" />
      </SessionClockProvider>,
    );
    await user.click(chip());
    act(() => chip().focus());
    await user.tab();
    await user.tab();
    await user.tab();
    expect(chip()).toHaveFocus();
    expect(chip()).toHaveAttribute("aria-expanded", "false");
  });

  it("AuthIndicator_should_GiveEachInstanceItsOwnMenuId_When_RenderedTwice", () => {
    render(
      <SessionClockProvider expiresInSeconds={mockAuth.expiresInSeconds} anchorKey={1} confirm={async () => true}>
        <AuthIndicator />
        <AuthIndicator variant="drawer" />
      </SessionClockProvider>,
    );
    const ids = screen.getAllByRole("button", { name: /Open account menu/ }).map((b) => b.getAttribute("aria-controls"));
    expect(new Set(ids).size).toBe(2);
  });

  it("AuthIndicator_should_KeepAccessibleName_When_CompactIconOnly", () => {
    render(<DrawerHarness compact />);
    expect(screen.getByRole("button", { name: NAME_42 })).toBeInTheDocument();
  });

  it("AuthIndicator_should_ShowExpiresSoonInTooltip_When_CompactSoonChipFocused", async () => {
    mockAuth = signedIn({ expiresInSeconds: 540 });
    render(<DrawerHarness compact />);
    act(() => chip().focus());
    const tip = await screen.findByRole("tooltip");
    expect(tip).toHaveTextContent("Expires soon");
    expect(tip).toHaveTextContent("Open account menu");
  });
});

import { act, fireEvent, render, screen } from "@testing-library/react";
import * as fs from "fs";
import * as path from "path";
import { clockTime } from "@/lib/auth/sessionDisplay";
import { signInCommand } from "@/lib/auth/signInCommand";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { ExpiryBanner } from "./ExpiryBanner";
import { WithClock, signedInAuth } from "./authTestSupport";

let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));

function Banner({ anchorKey = 1 }: { anchorKey?: number }) {
  return (
    <WithClock auth={mockAuth} anchorKey={anchorKey}>
      <ExpiryBanner />
    </WithClock>
  );
}

const advance = (seconds: number) =>
  act(() => {
    jest.advanceTimersByTime(seconds * 1000);
  });
const announcer = () => screen.getByTestId("expiry-announcer");

// Warm the lazy command chunk so no test depends on a cold import.
beforeAll(async () => {
  await import("./SignInCommand");
});

// Wall-clock text gains a weekday when the expiry is not today, so the start time is pinned.
const NOON = new Date(2026, 0, 14, 12, 0, 0);
const LATE_EVENING = new Date(2026, 0, 14, 22, 59, 0);

beforeEach(() => {
  jest.useFakeTimers({ now: NOON });
  mockAuth = signedInAuth({ expiresInSeconds: 700 });
  window.localStorage.clear();
});
afterEach(() => jest.useRealTimers());

describe("ExpiryBanner", () => {
  it("ExpiryBanner_should_AppearAtTenMinutesAndUpdateAtTwo_When_FakeTimersAdvance", () => {
    render(<Banner />);
    expect(screen.queryByTestId("expiry-banner")).toBeNull();
    const before = document.activeElement;

    advance(100);

    expect(screen.getByTestId("expiry-banner")).toHaveTextContent("Session ends in 10 minutes");
    expect(screen.getByRole("button", { name: "Show sign-in command" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeInTheDocument();
    expect(announcer()).toHaveTextContent("Session ends in 10 minutes");
    expect(document.activeElement).toBe(before);

    advance(480);

    expect(screen.getByTestId("expiry-banner")).toHaveTextContent("Session ends in 2 minutes");
    expect(announcer()).toHaveTextContent("Session ends in 2 minutes");
  });

  it("ux39_should_ChangeAnnouncerTwiceOnly_When_MinutesTick", () => {
    render(<Banner />);
    const texts: string[] = [];
    const observer = new MutationObserver(() => texts.push(announcer().textContent ?? ""));
    observer.observe(announcer(), { childList: true, characterData: true, subtree: true });

    for (let i = 0; i < 12; i += 1) {
      advance(60);
      texts.push(...observer.takeRecords().map(() => announcer().textContent ?? ""));
    }

    expect(texts).toEqual(["Session ends in 10 minutes", "Session ends in 2 minutes"]);
  });

  it("ExpiryBanner_should_NeverRender_When_TokenMethodOrOver48h", () => {
    mockAuth = signedInAuth({ method: "token", expiresInSeconds: undefined });
    const { rerender } = render(<Banner />);
    advance(3000);
    expect(screen.queryByTestId("expiry-banner")).toBeNull();

    mockAuth = signedInAuth({ expiresInSeconds: 49 * 3600 });
    rerender(<Banner anchorKey={2} />);
    advance(3000);
    expect(screen.queryByTestId("expiry-banner")).toBeNull();
    expect(announcer()).toBeEmptyDOMElement();
  });

  it("ux40_should_ReshowAtTwoMinutes_When_TenMinuteDismissed", () => {
    render(<Banner />);
    advance(100);

    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByTestId("expiry-banner")).toBeNull();
    advance(300);
    expect(screen.queryByTestId("expiry-banner")).toBeNull();
    advance(180);

    expect(screen.getByTestId("expiry-banner")).toHaveTextContent("Session ends in 2 minutes");
  });

  // jsdom has no layout, so a test says which chips have a box (the header chip is display:none below 900px).
  function layoutBoxFor(...rendered: string[]) {
    return jest.spyOn(HTMLElement.prototype, "getClientRects").mockImplementation(function (this: HTMLElement) {
      return (rendered.includes(this.textContent ?? "") ? [{}] : []) as unknown as DOMRectList;
    });
  }

  it("ux40_should_MoveFocusToChip_When_DismissHadFocus", () => {
    const rects = layoutBoxFor("chip");
    render(
      <>
        <button type="button" data-auth-chip>chip</button>
        <Banner />
      </>,
    );
    advance(100);
    const dismiss = screen.getByRole("button", { name: "Dismiss" });
    dismiss.focus();

    fireEvent.click(dismiss);

    expect(screen.getByRole("button", { name: "chip" })).toHaveFocus();
    rects.mockRestore();
  });

  it("ux40_should_FocusTheVisibleChip_When_FirstChipIsNotRendered", () => {
    const rects = layoutBoxFor("drawer chip");
    render(
      <>
        <button type="button" data-auth-chip>header chip</button>
        <button type="button" data-auth-chip>drawer chip</button>
        <Banner />
      </>,
    );
    advance(100);
    const dismiss = screen.getByRole("button", { name: "Dismiss" });
    dismiss.focus();

    fireEvent.click(dismiss);

    expect(screen.getByRole("button", { name: "drawer chip" })).toHaveFocus();
    rects.mockRestore();
  });

  it("ux40_should_MoveFocusToMain_When_VisibleChipRefusesFocus", () => {
    const rects = layoutBoxFor("chip");
    render(
      <>
        <main id="main-content" tabIndex={-1} />
        <button type="button" data-auth-chip>chip</button>
        <Banner />
      </>,
    );
    advance(100);
    const chip = screen.getByRole("button", { name: "chip" });
    jest.spyOn(chip, "focus").mockImplementation(() => undefined);
    const dismiss = screen.getByRole("button", { name: "Dismiss" });
    dismiss.focus();

    fireEvent.click(dismiss);

    expect(document.getElementById("main-content")).toHaveFocus();
    rects.mockRestore();
  });

  it("ux40_should_MoveFocusToMain_When_DismissHadFocusAndChipIsNotRendered", () => {
    render(
      <>
        <main id="main-content" tabIndex={-1} />
        <Banner />
      </>,
    );
    advance(100);
    const dismiss = screen.getByRole("button", { name: "Dismiss" });
    dismiss.focus();

    fireEvent.click(dismiss);

    expect(document.getElementById("main-content")).toHaveFocus();
  });

  it("ux41_should_ExpandCommandEqualToSignInCommand_When_ShowCommandPressed", async () => {
    render(<Banner />);
    advance(100);
    const toggle = screen.getByRole("button", { name: "Show sign-in command" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");

    fireEvent.click(toggle);

    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect((await screen.findByTestId("expiry-command", {}, { timeout: 5000 })).textContent).toBe(signInCommand(window.location.origin, undefined, undefined));
  });

  it.each([
    ["today", NOON],
    ["tomorrow", LATE_EVENING],
  ])("ux42_should_RefetchBeforeDecidingAndAnnounceExtendedOnce_When_VisibilityAfterSuspendAndNewExpiryIs_%s", async (_day, start) => {
    jest.setSystemTime(start);
    mockAuth = signedInAuth({ expiresInSeconds: 1000 });
    let finish: (v: boolean) => void = () => undefined;
    (mockAuth.refresh as jest.Mock).mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    const visibility = jest.spyOn(document, "visibilityState", "get");
    const { rerender } = render(<Banner />);

    visibility.mockReturnValue("hidden");
    fireEvent(document, new Event("visibilitychange"));
    advance(400);
    visibility.mockReturnValue("visible");
    fireEvent(document, new Event("visibilitychange"));

    expect(mockAuth.refresh).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("expiry-banner")).toBeNull();

    mockAuth = signedInAuth({ expiresInSeconds: 3600, refresh: mockAuth.refresh });
    rerender(<Banner anchorKey={2} />);
    await act(async () => finish(true));

    expect(screen.queryByTestId("expiry-banner")).toBeNull();
    const refetchedAt = new Date(start.getTime() + 400_000);
    const newExpiry = new Date(refetchedAt.getTime() + 3_600_000);
    expect(announcer().textContent).toBe(`Session extended until ${clockTime(newExpiry, refetchedAt)}`);
    visibility.mockRestore();
  });

  it("ux43_should_NotAnimate_When_StyleSourceRead", () => {
    const source = fs.readFileSync(path.join(__dirname, "ExpiryBanner.css.ts"), "utf8");

    expect(source).not.toMatch(/transition:|animation:|transform:/);
    expect(source).toContain("&:focus-visible");
  });
});

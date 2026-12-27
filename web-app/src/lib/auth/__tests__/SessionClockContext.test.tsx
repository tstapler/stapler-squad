import { act, render } from "@testing-library/react";
import { SessionClockProvider, useSessionClockValue } from "../SessionClockContext";
import type { SessionClock } from "../useSessionClock";

const confirm = async () => true;

function setup() {
  const seen: SessionClock[] = [];
  const Probe = () => {
    seen.push(useSessionClockValue());
    return null;
  };
  const ui = (seconds: number | undefined, anchorKey: number) => (
    <SessionClockProvider expiresInSeconds={seconds} anchorKey={anchorKey} confirm={confirm}>
      <Probe />
    </SessionClockProvider>
  );
  return { seen, ui };
}

describe("SessionClockProvider", () => {
  beforeAll(async () => {
    await import("../SessionClockDriver");
  });
  beforeEach(() => jest.useFakeTimers({ now: new Date("2026-11-30T12:00:00Z") }));
  afterEach(() => jest.useRealTimers());

  it("SessionClockProvider_should_NotShowPreviousSessionClock_When_ExpiryStopsThenReturns", async () => {
    const { seen, ui } = setup();
    const { rerender } = render(ui(700, 1));
    await act(async () => undefined);
    await act(async () => void jest.advanceTimersByTime(100_000));
    expect(seen[seen.length - 1]).toEqual({ remainingSeconds: 600, warning: "soon" });

    rerender(ui(undefined, 2));
    const afterSignOut = seen.length;
    rerender(ui(43_200, 2));
    await act(async () => undefined);

    expect(seen.slice(afterSignOut).every((c) => c.warning === "none")).toBe(true);
    expect(seen[seen.length - 1].remainingSeconds).toBe(43_200);
  });

  it("SessionClockProvider_should_NotShowPreviousAnchorClock_When_AnchorKeyChanges", async () => {
    const { seen, ui } = setup();
    const { rerender } = render(ui(700, 1));
    await act(async () => undefined);
    await act(async () => void jest.advanceTimersByTime(100_000));
    expect(seen[seen.length - 1].warning).toBe("soon");
    const before = seen.length;

    rerender(ui(700, 2));
    await act(async () => undefined);

    expect(seen.slice(before).every((c) => c.warning === "none" && c.remainingSeconds === 700)).toBe(true);
  });
});

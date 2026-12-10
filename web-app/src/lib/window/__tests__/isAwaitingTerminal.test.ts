import { SessionStatus } from "@/gen/session/v1/types_pb";
import { isAwaitingTerminal } from "../isAwaitingTerminal";

describe("isAwaitingTerminal", () => {
  it.each([SessionStatus.CREATING, SessionStatus.RESTORING, SessionStatus.ACTIVE])(
    "should_BeTrue_When_SessionIsStartingOrLive (%s)",
    (status) => expect(isAwaitingTerminal(status)).toBe(true),
  );

  it.each([
    SessionStatus.STOPPED,
    SessionStatus.CRASHED,
    SessionStatus.HIBERNATED,
    SessionStatus.PERMANENTLY_FAILED,
    SessionStatus.PAUSED,
    undefined,
  ])("should_BeFalse_When_NoTerminalCanComeUp (%s)", (status) => expect(isAwaitingTerminal(status)).toBe(false));
});

import { markSessionAuthenticated, setSigningOut, onSessionExpired, reauthReload, reloadAfterReauth, runSessionExpired } from "../authEvents";

describe("authEvents", () => {
  beforeEach(() => markSessionAuthenticated());

  it("runSessionExpired_should_RunFallbackOnce_When_NoHandlerAndRepeated", () => {
    const fallback = jest.fn();

    expect(runSessionExpired("expired", "/a", fallback)).toBe(true);
    expect(runSessionExpired("expired", "/a", fallback)).toBe(false);

    expect(fallback).toHaveBeenCalledTimes(1);
  });

  it("runSessionExpired_should_FireForDifferentNext_When_PageChanged", () => {
    const fallback = jest.fn();
    runSessionExpired("expired", "/a", fallback);
    runSessionExpired("expired", "/b", fallback);

    expect(fallback).toHaveBeenCalledTimes(2);
  });

  it("onSessionExpired_should_StopCalling_When_Unsubscribed", () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);
    off();
    const fallback = jest.fn();

    runSessionExpired("expired", "/a", fallback);

    expect(handler).not.toHaveBeenCalled();
    expect(fallback).toHaveBeenCalledTimes(1);
  });

  it("reloadAfterReauth_should_ReloadThePage_When_Called", () => {
    const spy = jest.spyOn(reauthReload, "reload").mockImplementation(() => undefined);

    reloadAfterReauth();

    expect(spy).toHaveBeenCalledTimes(1);
    spy.mockRestore();
  });

  it("runSessionExpired_should_DropEvent_When_SigningOut", () => {
    const fallback = jest.fn();
    setSigningOut(true);

    expect(runSessionExpired("expired", "/a", fallback)).toBe(false);
    setSigningOut(false);

    expect(fallback).not.toHaveBeenCalled();
    expect(runSessionExpired("expired", "/a", fallback)).toBe(true);
  });
});

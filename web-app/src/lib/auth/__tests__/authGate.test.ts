import { canCallApi } from "../authGate";

const base = { loading: false, loadState: "ready" as const, authEnabled: false, authenticated: false };

describe("canCallApi", () => {
  it("canCallApi_should_BeTrue_When_AuthOffOrSignedIn", () => {
    expect(canCallApi(base)).toBe(true);
    expect(canCallApi({ ...base, authEnabled: true, authenticated: true })).toBe(true);
  });

  it("canCallApi_should_BeFalse_When_LoadingOrSignedOutWithAuthOn", () => {
    expect(canCallApi({ ...base, loading: true })).toBe(false);
    expect(canCallApi({ ...base, authEnabled: true })).toBe(false);
  });

  it("canCallApi_should_BeFalse_When_NeverSettledAndStatusFetchFailed", () => {
    expect(canCallApi({ ...base, loadState: "error" })).toBe(false);
  });

  it("canCallApi_should_StayTrue_When_ReadyThenRefreshFailed", () => {
    expect(canCallApi({ ...base, loadState: "error", hasLoaded: true, authEnabled: true, authenticated: true })).toBe(true);
  });
});

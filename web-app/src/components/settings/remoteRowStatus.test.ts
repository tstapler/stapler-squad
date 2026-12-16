import { statusFromOutcome, failureMessage, omitKey } from "./remoteRowStatus";
import type { StdioOutcome } from "./useStdioRemoteFlow";

const failedResult = (extra: object = {}) => ({
  success: false,
  hostKeyUnknown: false,
  fingerprint: "",
  errorMessage: "",
  ...extra,
});

describe("statusFromOutcome", () => {
  it("shows a failed non-host-key probe as failed with the first failing step, not as unverified", () => {
    const outcome: StdioOutcome = {
      success: false,
      cancelled: false,
      result: failedResult({
        report: { steps: [{ id: "wrapper_found", outcome: "pass", cause: "" }, { id: "ssh_banner", outcome: "fail", cause: "wrapper exited" }] },
      }),
    };

    expect(statusFromOutcome(outcome)).toEqual({ state: "failed", message: "ssh_banner: wrapper exited" });
  });

  it("prefers the server's error message and falls back to a generic one", () => {
    expect(statusFromOutcome({ success: false, cancelled: false, errorMessage: "rpc down" })).toEqual({ state: "failed", message: "rpc down" });
    expect(statusFromOutcome({ success: false, cancelled: false, result: failedResult() })).toEqual({ state: "failed", message: "Connection failed." });
  });

  it("keeps cancelled and never-tested outcomes unverified and a trust prompt as needs-trust", () => {
    expect(statusFromOutcome(null)).toEqual({ state: "unverified" });
    expect(statusFromOutcome({ success: false, cancelled: true })).toEqual({ state: "unverified" });
    expect(
      statusFromOutcome({ success: false, cancelled: false, result: failedResult({ hostKeyUnknown: true, fingerprint: "SHA256:x" }) })
    ).toEqual({ state: "needs-trust", fingerprint: "SHA256:x", justSaved: true });
  });
});

describe("failureMessage", () => {
  it("uses the error message, then the first failed step, then a default", () => {
    expect(failureMessage(failedResult({ errorMessage: "boom" }))).toBe("boom");
    expect(failureMessage(undefined, "net")).toBe("net");
    expect(failureMessage(undefined)).toBe("Connection failed.");
  });
});

describe("omitKey", () => {
  it("drops one name without mutating the original", () => {
    const before = { a: { state: "connected" }, b: { state: "unverified" } };

    expect(omitKey(before, "a")).toEqual({ b: { state: "unverified" } });
    expect(before).toHaveProperty("a");
  });
});

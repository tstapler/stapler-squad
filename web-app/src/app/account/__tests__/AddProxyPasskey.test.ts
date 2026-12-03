import { describeRegistrationError } from "../AddProxyPasskey";

function namedError(name: string, message = "x"): Error {
  const e = new Error(message);
  e.name = name;
  return e;
}

describe("describeRegistrationError", () => {
  it("should_ReportCancelledNotFailure_When_NotAllowedError", () => {
    expect(describeRegistrationError(namedError("NotAllowedError"))).toEqual({ kind: "cancelled", message: "Cancelled, try again" });
  });

  it("should_NameTheSiteNameRejection_When_SecurityError", () => {
    expect(describeRegistrationError(namedError("SecurityError"))).toEqual({
      kind: "failed",
      message: "This address cannot use passkeys (the browser rejected the site name)",
    });
  });

  it.each([
    "finish registration failed: registration failed: Error validating origin",
    "begin registration failed: forbidden: origin mismatch",
    "begin registration failed: no valid rpID for host",
  ])("should_SayOriginNotEnabled_When_ServerRejectsOrigin (%s)", (message) => {
    expect(describeRegistrationError(new Error(message))).toEqual({ kind: "failed", message: "This origin is not enabled for passkeys" });
  });

  it("should_PassThroughTheMessage_When_Unrecognised", () => {
    expect(describeRegistrationError(new Error("boom"))).toEqual({ kind: "failed", message: "boom" });
  });
});

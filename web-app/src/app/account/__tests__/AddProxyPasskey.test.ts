import { PasskeyHttpError } from "@/lib/auth/passkey";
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

  it("should_SayOriginNotEnabled_When_StatusIs403_WhateverTheText", () => {
    expect(describeRegistrationError(new PasskeyHttpError(403, "begin registration failed: forbidden", "forbidden"))).toEqual({
      kind: "failed",
      message: "This origin is not enabled for passkeys",
    });
  });

  it("should_SaySessionEnded_When_StatusIs401", () => {
    expect(describeRegistrationError(new PasskeyHttpError(401, "begin registration failed: unauthorized", "unauthorized"))).toEqual({
      kind: "failed",
      message: "Your session ended, sign in again",
    });
  });

  it.each([
    new Error("boom"),
    new PasskeyHttpError(500, "begin registration failed: internal error", "internal error"),
    "not an error",
  ])("should_ShowFriendlyDefaultNotTheRawText_When_Unmapped (%s)", (error) => {
    expect(describeRegistrationError(error)).toEqual({ kind: "failed", message: "Couldn't add the passkey. Try again." });
  });
});

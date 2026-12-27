import { expiryWarning } from "../expiryWarning";

describe("expiryWarning", () => {
  it("expiryWarning_should_ReturnNoneSoonImminentExpired_When_RemainingCrossesThresholds", () => {
    expect(expiryWarning(601)).toBe("none");
    expect(expiryWarning(600)).toBe("soon");
    expect(expiryWarning(121)).toBe("soon");
    expect(expiryWarning(120)).toBe("imminent");
    expect(expiryWarning(1)).toBe("imminent");
    expect(expiryWarning(0, true)).toBe("expired");
  });

  it("expiryWarning_should_NotReturnExpired_When_ConfirmingRefetchIsAuthenticated", () => {
    expect(expiryWarning(0, false)).toBe("imminent");
  });

  it("expiryWarning_should_ReturnNone_When_NoExpiry", () => {
    expect(expiryWarning(undefined)).toBe("none");
  });
});

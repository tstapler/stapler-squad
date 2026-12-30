/**
 * Branch-coverage tests for deriveSendBackErrorCopy — the pure decision
 * matrix extracted from SendBackFeedbackBox's handleSubmit catch block.
 * SendBackFeedbackBox.test.tsx keeps only the DOM-level tests that this
 * copy actually renders and wires up Retry correctly; the branch logic
 * itself belongs here.
 */

import { deriveSendBackErrorCopy, SendBackError } from "./SendBackError";

describe("deriveSendBackErrorCopy", () => {
  it("falls back to the generic headline for a plain (non-SendBackError) rejection", () => {
    const copy = deriveSendBackErrorCopy(new Error("network exploded"));
    expect(copy).toEqual({ headline: "Failed to send back", message: "network exploded" });
  });

  it('uses the generic headline for failedAt="transition" — nothing changed server-side', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("transition", "review", new Error("cas mismatch")));
    expect(copy.headline).toBe("Failed to send back");
    expect(copy.retryable).toBeUndefined();
  });

  it('failedAt="triage" landing at "ready" points at "Regenerate Plan with This Feedback" and is not retryable', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("triage", "ready", new Error("triage failed")));
    expect(copy.headline).toBe("Sent back, but retriage didn't start");
    expect(copy.message).toMatch(/Regenerate Plan with This Feedback/);
    expect(copy.message).not.toMatch(/Trigger Triage/);
    expect(copy.retryable).toBeUndefined();
  });

  it('failedAt="reject" uses the generic headline — nothing changed server-side', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("reject", "idea", new Error("reject failed")));
    expect(copy).toEqual({ headline: "Failed to send back", message: "reject failed" });
  });

  it('failedAt="transition" after the rejection was saved says so and is retryable', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("transition", "review", new Error("cas mismatch"), true));
    expect(copy.headline).toBe("Feedback saved, but the item didn't move");
    expect(copy.message).toMatch(/cas mismatch/);
    expect(copy.retryable).toBe(true);
  });

  it('failedAt="triage" for an item with no plan does not claim the feedback was recorded', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("triage", "ready", new Error("triage failed"), false));
    expect(copy.message).toMatch(/no plan/);
    expect(copy.retryable).toBeUndefined();
  });

  it('itemStatusAfterFailure="idea" (any failedAt) names "idea", makes no "will fail" claim, and is retryable', () => {
    const copy = deriveSendBackErrorCopy(new SendBackError("triage", "idea", new Error("triage failed")));
    expect(copy.headline).toBe("Sent back, but retriage didn't start");
    expect(copy.message).toMatch(/moved back to "idea"/);
    expect(copy.message).not.toMatch(/resubmitting.*will fail/i);
    expect(copy.retryable).toBe(true);
  });
});

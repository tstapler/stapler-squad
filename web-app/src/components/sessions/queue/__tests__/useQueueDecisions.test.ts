import { act, renderHook } from "@testing-library/react";
import { useQueueDecisions } from "../useQueueDecisions";
import { markResolvedHere } from "../queueFeedback";
import { makeApprovalItem, makeReviewItem } from "./queueFixtures";
import type { ReviewItem } from "@/gen/session/v1/types_pb";

const approval = makeApprovalItem("sess-1");
const approvalId = approval.metadata["pending_approval_id"];
const other = makeReviewItem({ sessionId: "sess-2" });

function mount(approveRequest = jest.fn().mockResolvedValue(undefined), density: "dense" | "legacy" = "dense") {
  const deps = {
    density,
    skipSession: jest.fn().mockResolvedValue(undefined),
    acknowledgeSession: jest.fn(),
    onAcknowledged: jest.fn(),
    approveRequest,
    denyRequest: jest.fn().mockResolvedValue(undefined),
  };
  const view = renderHook(({ allItems }) => useQueueDecisions({ ...deps, allItems }), {
    initialProps: { allItems: [approval, other] as ReviewItem[] },
  });
  return { ...view, deps };
}

afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});

describe("useQueueDecisions", () => {
  it("runDecision approves, then acknowledges the session", async () => {
    let land = () => {};
    const { result, deps } = mount(jest.fn(() => new Promise<void>((resolve) => { land = resolve; })));
    await act(async () => { result.current.runDecision("sess-1", approvalId, "approve"); });
    expect(deps.acknowledgeSession).not.toHaveBeenCalled();
    await act(async () => { land(); });
    expect(deps.approveRequest).toHaveBeenCalledWith(approvalId);
    expect(deps.denyRequest).not.toHaveBeenCalled();
    expect(deps.acknowledgeSession).toHaveBeenCalledWith("sess-1");
    expect(deps.onAcknowledged).toHaveBeenCalledWith("sess-1");
    expect(result.current.locallyResolved.current.has("sess-1")).toBe(true);
  });

  it("ignores a second decision while the first is in flight", async () => {
    const approve = jest.fn(() => new Promise<void>(() => {}));
    const { result } = mount(approve);
    await act(async () => {
      result.current.runDecision("sess-1", approvalId, "approve");
      result.current.runDecision("sess-1", approvalId, "approve");
    });
    expect(approve).toHaveBeenCalledTimes(1);
  });

  it("skipDenseRow hides the row until the Undo window ends", async () => {
    jest.useFakeTimers();
    const { result, deps } = mount();
    act(() => result.current.skipDenseRow(other, [approval, other]));
    expect(result.current.skipUndo.hiddenIds.has("sess-2")).toBe(true);
    expect(result.current.withoutSkipped([approval, other])).toEqual([approval]);
    await act(async () => { jest.advanceTimersByTime(5_999); });
    expect(deps.skipSession).not.toHaveBeenCalled();
    await act(async () => { jest.advanceTimersByTime(1); });
    expect(deps.skipSession).toHaveBeenCalledWith("sess-2");
  });

  it("reports items that left the queue without this window resolving them", async () => {
    const { result, rerender } = mount();
    expect(result.current.elsewhere).toBeNull();
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toEqual({ kind: "elsewhere", count: 1 });
  });

  it("stays quiet when the departed item was resolved here", async () => {
    const { result, rerender } = mount();
    await act(async () => { result.current.runDecision("sess-1", approvalId, "approve"); });
    rerender({ allItems: [other] });
    expect(result.current.elsewhere).toBeNull();
  });

  it("leaves the session in the queue when the decision fails", async () => {
    jest.spyOn(console, "error").mockImplementation(() => {});
    const { result, deps } = mount();
    deps.denyRequest.mockRejectedValue(new Error("nope"));
    await act(async () => { result.current.runDecision("sess-1", approvalId, "deny"); });
    expect(deps.denyRequest).toHaveBeenCalledWith(approvalId);
    expect(deps.acknowledgeSession).not.toHaveBeenCalled();
    expect(result.current.locallyResolved.current.has("sess-1")).toBe(false);
  });

  it("does not acknowledge away a newer approval raised while the decision was in flight", async () => {
    let land = () => {};
    const { result, rerender, deps } = mount(jest.fn(() => new Promise<void>((resolve) => { land = resolve; })));
    await act(async () => { result.current.runDecision("sess-1", approvalId, "approve"); });
    rerender({ allItems: [makeApprovalItem("sess-1", { pending_approval_id: "newer" }), other] });
    await act(async () => { land(); });
    expect(deps.approveRequest).toHaveBeenCalledWith(approvalId);
    expect(deps.acknowledgeSession).not.toHaveBeenCalled();
  });

  it("does not skip away a different ask that arrived during the Undo window", async () => {
    jest.useFakeTimers();
    const { result, rerender, deps } = mount();
    act(() => result.current.skipDenseRow(other, [approval, other]));
    const newAsk = makeApprovalItem("sess-2");
    rerender({ allItems: [approval, newAsk] });
    expect(result.current.withoutSkipped([approval, newAsk])).toEqual([approval, newAsk]);
    await act(async () => { jest.advanceTimersByTime(6_000); });
    expect(deps.skipSession).not.toHaveBeenCalled();
  });

  it("does not report its own skip as resolved elsewhere", async () => {
    jest.useFakeTimers();
    const { result, rerender } = mount();
    act(() => result.current.skipDenseRow(other, [approval, other]));
    await act(async () => { jest.advanceTimersByTime(6_000); });
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toBeNull();
  });

  it("forgets a failed skip, so a later departure is reported", async () => {
    jest.useFakeTimers();
    const { result, rerender, deps } = mount();
    deps.skipSession.mockRejectedValue(new Error("nope"));
    act(() => result.current.skipDenseRow(other, [approval, other]));
    await act(async () => { jest.advanceTimersByTime(6_000); });
    expect(deps.skipSession).toHaveBeenCalledWith("sess-2");
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toEqual({ kind: "elsewhere", count: 1 });
  });

  it("counts a skip as its own as soon as the write starts, before it settles", async () => {
    jest.useFakeTimers();
    const { result, rerender, deps } = mount();
    deps.skipSession.mockReturnValue(new Promise<void>(() => {}));
    act(() => result.current.skipDenseRow(other, [approval, other]));
    await act(async () => { jest.advanceTimersByTime(6_000); });
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toBeNull();
  });

  it("stays quiet about a session resolved from the detail pane", () => {
    const { result, rerender } = mount();
    markResolvedHere("sess-2");
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toBeNull();
  });

  it("reports a session that was resolved here, came back and was then handled elsewhere", async () => {
    const { result, rerender } = mount();
    await act(async () => { result.current.runDecision("sess-1", approvalId, "approve"); });
    rerender({ allItems: [other] });
    rerender({ allItems: [approval, other] });
    rerender({ allItems: [other] });
    expect(result.current.elsewhere).toEqual({ kind: "elsewhere", count: 1 });
  });

  it("hands focus to the neighbouring row on Skip", () => {
    jest.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => { cb(0); return 0; });
    const row = document.body.appendChild(document.createElement("div"));
    row.dataset.testid = "review-item-sess-1";
    row.tabIndex = -1;
    const { result } = mount();
    act(() => result.current.skipDenseRow(other, [approval, other]));
    expect(document.activeElement).toBe(row);
    row.remove();
  });

  it("clears the resolved-elsewhere notice after six seconds", () => {
    jest.useFakeTimers();
    const { result, rerender } = mount();
    rerender({ allItems: [approval] });
    act(() => { jest.advanceTimersByTime(5_999); });
    expect(result.current.elsewhere).not.toBeNull();
    act(() => { jest.advanceTimersByTime(1); });
    expect(result.current.elsewhere).toBeNull();
  });

  it("neither hides rows nor reports departures in the legacy layout", () => {
    const { result, rerender } = mount(undefined, "legacy");
    act(() => result.current.skipRows([other]));
    expect(result.current.withoutSkipped([approval, other])).toEqual([approval, other]);
    rerender({ allItems: [approval] });
    expect(result.current.elsewhere).toBeNull();
  });
});

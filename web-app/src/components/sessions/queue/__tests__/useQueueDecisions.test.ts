import { act, renderHook } from "@testing-library/react";
import { useQueueDecisions } from "../useQueueDecisions";
import { makeApprovalItem, makeReviewItem } from "./queueFixtures";
import type { ReviewItem } from "@/gen/session/v1/types_pb";

const approval = makeApprovalItem("sess-1");
const approvalId = approval.metadata["pending_approval_id"];
const other = makeReviewItem({ sessionId: "sess-2" });

function mount(approveRequest = jest.fn().mockResolvedValue(undefined)) {
  const deps = {
    density: "dense" as const,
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

afterEach(() => jest.useRealTimers());

describe("useQueueDecisions", () => {
  it("runDecision approves, then acknowledges the session", async () => {
    const { result, deps } = mount();
    await act(async () => { result.current.runDecision("sess-1", approvalId, "approve"); });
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
    expect(deps.skipSession).not.toHaveBeenCalled();
    await act(async () => { jest.advanceTimersByTime(6_000); });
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
});

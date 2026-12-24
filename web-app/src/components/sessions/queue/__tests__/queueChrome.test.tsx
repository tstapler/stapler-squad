import { useRef, useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { SessionStatus } from "@/gen/session/v1/types_pb";
import type { Session } from "@/gen/session/v1/types_pb";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { QueueDenseChrome } from "../QueueDenseChrome";
import { QueueFilterSheet } from "../QueueFilterSheet";
import { QueueModeFrame } from "../QueueModeFrame";
import { QueueStrip } from "../QueueStrip";
import { selectQueueStatus } from "../useQueueStatusSlot";
import { Code, ConnectError } from "@connectrpc/connect";
import { isAlreadyHandled } from "../queueFeedback";

describe("selectQueueStatus", () => {
  it("says how old the data is while offline (UX-16)", () => {
    expect(selectQueueStatus({ online: false, staleSeconds: 35, newCount: 0 })?.text).toBe("Offline: actions need a connection. Showing data from under a minute ago");
    expect(selectQueueStatus({ online: false, staleSeconds: null, newCount: 0 })?.text).toBe("Offline: actions need a connection");
  });

  it("prioritizes offline over stale over new", () => {
    expect(selectQueueStatus({ online: false, staleSeconds: 90, newCount: 3 })?.kind).toBe("offline");
    expect(selectQueueStatus({ online: true, staleSeconds: 90, newCount: 3 })).toMatchObject({ kind: "stale", text: "Showing data from 1m ago" });
    expect(selectQueueStatus({ online: true, staleSeconds: null, newCount: 3 })).toMatchObject({ kind: "new", text: "3 new, tap to show" });
    expect(selectQueueStatus({ online: true, staleSeconds: null, newCount: 0 })).toBeNull();
  });
});

describe("QueueStrip", () => {
  it("shows one count, the filter badge and one status slot with its action", () => {
    const onStatusAction = jest.fn();
    render(
      <QueueStrip count={14} oldestLabel="31m" activeFilterCount={2} onOpenFilters={jest.fn()}
        status={{ kind: "stale", text: "Showing data from 2m ago", action: "retry" }} onStatusAction={onStatusAction} />
    );
    expect(screen.getByTestId("queue-strip-count")).toHaveTextContent("14 need you");
    expect(screen.getByTestId("queue-strip-filter")).toHaveTextContent("Filter (2)");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onStatusAction).toHaveBeenCalledWith("retry");
  });

  it("renders no status slot when there is nothing to say", () => {
    render(<QueueStrip count={0} activeFilterCount={0} onOpenFilters={jest.fn()} status={null} />);
    expect(screen.getByTestId("queue-status-slot")).toBeEmptyDOMElement();
    expect(screen.getByTestId("queue-strip-filter")).toHaveTextContent(/^Filter$/);
  });
});

describe("QueueFilterSheet", () => {
  function Host() {
    const [open, setOpen] = useState(false);
    const trigger = useRef<HTMLButtonElement>(null);
    return (
      <>
        <button ref={trigger} onClick={() => setOpen(true)}>{/* analytics-exempt */}Open filters</button>
        <QueueFilterSheet open={open} activeCount={2} onClear={jest.fn()} onClose={() => setOpen(false)} returnFocusRef={trigger}>
          <p>controls</p>
        </QueueFilterSheet>
      </>
    );
  }

  const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

  it("closes on Escape, a backdrop tap and Done, and returns focus to the trigger each time", async () => {
    render(<Host />);
    const trigger = screen.getByRole("button", { name: "Open filters" });
    const open = async () => {
      trigger.focus();
      fireEvent.click(trigger);
      await settle();
      expect(screen.getByTestId("queue-filter-sheet")).toBeInTheDocument();
    };
    const closed = async () => {
      await settle();
      expect(screen.queryByTestId("queue-filter-sheet")).toBeNull();
      expect(trigger).toHaveFocus();
    };
    await open();
    fireEvent.keyDown(screen.getByRole("button", { name: "Done" }), { key: "Escape" });
    await closed();
    await open();
    fireEvent.pointerDown(screen.getByTestId("queue-filter-sheet-overlay"));
    await closed();
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    await closed();
  });
});

describe("QueueDenseChrome", () => {
  const owner = { id: "g1", itemId: "item-1", questionText: "[Owner action] Pick a region" } as PlainGuidanceRequest;
  const working = { id: "w1", title: "Builder", status: SessionStatus.ACTIVE } as unknown as Session;

  it("renders lane chips with counts, opens one lane, and keeps legacy testids", () => {
    const onOpenBacklogItem = jest.fn();
    render(
      <QueueDenseChrome ownerActionRequests={[owner]} planReviewItems={[]} workingSessions={[working]}
        onOpenBacklogItem={onOpenBacklogItem} onOpenSession={jest.fn()} />
    );
    expect(screen.queryByTestId("lane-chip-plans")).toBeNull();
    expect(screen.getByTestId("lane-chip-questions")).toHaveTextContent("Questions 1");
    fireEvent.click(screen.getByTestId("lane-chip-questions"));
    expect(screen.getByTestId("lane-chip-questions")).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(screen.getByTestId("owner-action-item-g1"));
    expect(onOpenBacklogItem).toHaveBeenCalledWith("item-1");
    fireEvent.click(screen.getByTestId("lane-chip-working"));
    expect(screen.queryByTestId("owner-action-item-g1")).toBeNull();
    expect(screen.getByTestId("working-session-w1")).toHaveTextContent("In progress");
  });

  it("renders nothing when every lane is empty", () => {
    const { container } = render(
      <QueueDenseChrome ownerActionRequests={[]} planReviewItems={[]} workingSessions={[]} onOpenBacklogItem={jest.fn()} onOpenSession={jest.fn()} />
    );
    expect(container).toBeEmptyDOMElement();
  });
});

describe("QueueModeFrame", () => {
  it("adds no frame at legacy density", () => {
    render(<QueueModeFrame density="legacy"><p data-testid="child" /></QueueModeFrame>);
    expect(screen.queryByTestId("queue-mode-frame")).toBeNull();
  });

  it("keeps its children mounted when the density flips", () => {
    const frame = (density: "legacy" | "dense") => <QueueModeFrame density={density}><p data-testid="child" /></QueueModeFrame>;
    const { rerender } = render(frame("legacy"));
    const child = screen.getByTestId("child");
    rerender(frame("dense"));
    expect(screen.getByTestId("child")).toBe(child);
    rerender(frame("legacy"));
    expect(screen.getByTestId("child")).toBe(child);
  });

  it("wraps children in one frame element at dense density", () => {
    render(<QueueModeFrame density="dense"><p data-testid="child" /></QueueModeFrame>);
    expect(screen.getByTestId("queue-mode-frame")).toContainElement(screen.getByTestId("child"));
  });
});

describe("isAlreadyHandled", () => {
  it("treats not-found and auto-resolved as handled but a CI block as a failure", () => {
    expect(isAlreadyHandled(new ConnectError("approval not found", Code.NotFound))).toBe(true);
    expect(isAlreadyHandled(new ConnectError("already auto-resolved by rule", Code.FailedPrecondition))).toBe(true);
    expect(isAlreadyHandled(new ConnectError("Approval blocked: CI is failing on this branch", Code.FailedPrecondition))).toBe(false);
    expect(isAlreadyHandled(new ConnectError("boom", Code.Unavailable))).toBe(false);
  });
});

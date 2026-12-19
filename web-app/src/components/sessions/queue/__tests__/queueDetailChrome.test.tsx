import { createRef } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueueActionTray } from "../QueueActionTray";
import { QueueDetailHeader } from "../QueueDetailHeader";
import { itemPositionLabel } from "../queueCounting";
import type { QueueDecisionApi } from "../QueueDecisionActions";
import { useSuppressTouchTerminalFocus } from "../useSuppressTouchTerminalFocus";
import { makeApprovalItem } from "./queueFixtures";

const api: QueueDecisionApi = { gate: { blocked: false }, phase: { phase: "idle" }, onApprove: jest.fn(), onDeny: jest.fn(), onSkip: jest.fn(), onRetry: jest.fn() };

describe("QueueDetailHeader", () => {
  const base = { title: "Fix build", position: 2, total: 5, onClose: jest.fn(), onMore: jest.fn(), tabsExpanded: false, onToggleTabs: jest.fn() };

  it("reads Item N of M, collapses the tab band behind Details and passes the more button ref", () => {
    const ref = createRef<HTMLButtonElement>();
    const onToggleTabs = jest.fn();
    render(<QueueDetailHeader {...base} ref={ref} onToggleTabs={onToggleTabs} />);
    expect(screen.getByTestId("queue-position")).toHaveTextContent(itemPositionLabel(2, 5));
    expect(screen.getByTestId("queue-toggle-tabs")).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(screen.getByTestId("queue-toggle-tabs"));
    expect(onToggleTabs).toHaveBeenCalled();
    expect(ref.current).toBe(screen.getByTestId("more-actions-button"));
  });

  it("shows header Prev/Next only when given (wide pane has no tray)", () => {
    const { rerender } = render(<QueueDetailHeader {...base} />);
    expect(screen.queryByTestId("queue-header-prev")).toBeNull();
    const onNext = jest.fn();
    rerender(<QueueDetailHeader {...base} onPrevious={jest.fn()} onNext={onNext} />);
    fireEvent.click(screen.getByTestId("queue-header-next"));
    expect(onNext).toHaveBeenCalled();
  });

  it("omits the position for an item outside the visible queue", () => {
    render(<QueueDetailHeader {...base} position={0} />);
    expect(screen.queryByTestId("queue-position")).toBeNull();
  });
});

describe("QueueActionTray", () => {
  it("steps with Prev/Next, shows what is next and carries the decision buttons", () => {
    const onPrevious = jest.fn();
    const onNext = jest.fn();
    render(<QueueActionTray item={makeApprovalItem("s1")} api={api} position={2} total={5} nextTitle="Add docs" onPrevious={onPrevious} onNext={onNext} />);
    fireEvent.click(screen.getByTestId("queue-tray-prev"));
    fireEvent.click(screen.getByTestId("queue-tray-next"));
    expect(onPrevious).toHaveBeenCalled();
    expect(onNext).toHaveBeenCalled();
    expect(screen.getByTestId("queue-action-tray")).toHaveTextContent("Item 2 of 5 · Next: Add docs");
    fireEvent.click(screen.getByTestId("queue-approve-s1"));
    expect(api.onApprove).toHaveBeenCalled();
  });
});

describe("useSuppressTouchTerminalFocus", () => {
  function Harness({ enabled }: { enabled: boolean }) {
    const ref = createRef<HTMLDivElement>();
    return <Wrapper refObj={ref} enabled={enabled} />;
  }
  function Wrapper({ refObj, enabled }: { refObj: React.RefObject<HTMLDivElement | null>; enabled: boolean }) {
    useSuppressTouchTerminalFocus(refObj, enabled);
    return (
      <div ref={refObj} data-testid="root">
        <div className="xterm"><textarea data-testid="term-input" /></div>
        <input data-testid="other" />
      </div>
    );
  }

  it("blurs a terminal that focused itself without a tap (the advance case)", () => {
    render(<Harness enabled />);
    screen.getByTestId("term-input").focus();
    expect(screen.getByTestId("term-input")).not.toHaveFocus();
  });

  it("lets a tap inside the terminal focus it", () => {
    render(<Harness enabled />);
    fireEvent.pointerDown(screen.getByTestId("term-input"));
    screen.getByTestId("term-input").focus();
    expect(screen.getByTestId("term-input")).toHaveFocus();
  });

  it("never touches other inputs and does nothing when disabled", () => {
    const { rerender } = render(<Harness enabled />);
    screen.getByTestId("other").focus();
    expect(screen.getByTestId("other")).toHaveFocus();
    rerender(<Harness enabled={false} />);
    screen.getByTestId("term-input").focus();
    expect(screen.getByTestId("term-input")).toHaveFocus();
  });
});

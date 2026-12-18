import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { AttentionReason } from "@/gen/session/v1/types_pb";
import { AskPanel } from "../AskPanel";
import { selectAskPanelContent } from "../askPanelContent";
import { QueueTerminalState } from "../QueueTerminalState";
import { QueueDecisionActions, type QueueDecisionApi } from "../QueueDecisionActions";
import { COPY } from "../queueFeedback";
import { makeApprovalItem, makeReviewItem, NOW_MS } from "./queueFixtures";
import { setTerminalConnectionStatus, clearTerminalConnectionStatus } from "@/lib/terminal/terminalConnectionStatus";

const approval = makeApprovalItem("s1", { risk_level: "high", tool_name: "Bash", escalation_reason_category: "destructive_command" }, { path: "/w/s1", branch: "feat" });

describe("selectAskPanelContent", () => {
  it("shows an approval's command in code style with severity, age and details", () => {
    const c = selectAskPanelContent(approval, NOW_MS);
    expect(c).toMatchObject({ kind: "approval", heading: "Wants to run", text: "rm -rf build/", monospace: true, ageLabel: "7m" });
    expect(c.severity?.label).toBe("High");
    expect(c.details).toEqual([
      { label: "Directory", value: "/w/s1" }, { label: "Branch", value: "feat" },
      { label: "Tool", value: "Bash" }, { label: "Why flagged", value: "destructive command" },
    ]);
  });

  it("never invents a severity for non-approvals and keeps unknown severity explicit", () => {
    expect(selectAskPanelContent(makeReviewItem({ reason: AttentionReason.STALE }), NOW_MS).severity).toBeNull();
    expect(selectAskPanelContent(makeApprovalItem("s2"), NOW_MS).severity?.label).toBe("Severity not recorded");
  });

  it.each([
    [AttentionReason.INPUT_REQUIRED, "Agent asks"],
    [AttentionReason.STALE, "Why it is here"],
    [AttentionReason.ERROR_STATE, "What failed"],
    [AttentionReason.TASK_COMPLETE, "Last message"],
    [AttentionReason.UNCOMMITTED_CHANGES, "Uncommitted changes"],
  ])("labels reason %s as %s when the server sent a message", (reason, heading) => {
    expect(selectAskPanelContent(makeReviewItem({ reason, askSnippet: "hello" }), NOW_MS).heading).toBe(heading);
  });

  it.each([AttentionReason.INPUT_REQUIRED, AttentionReason.TASK_COMPLETE, AttentionReason.IDLE])(
    "labels reason %s as Status, not Last message, when there is no message", (reason) => {
      expect(selectAskPanelContent(makeReviewItem({ reason, context: "Claude turn complete" }), NOW_MS).heading).toBe("Status");
    });
});

describe("AskPanel", () => {
  it("paints the ask in the first frame with no terminal and no network", () => {
    render(<AskPanel item={approval} nowMs={NOW_MS} />);
    expect(screen.getByTestId("queue-ask-panel")).toBeInTheDocument();
    expect(screen.getByTestId("ask-text")).toHaveTextContent("rm -rf build/");
    expect(screen.getByTestId("ask-severity")).toHaveTextContent("High");
  });

  it("offers More for a long message, expands it, and folds again for the next item", () => {
    const long = makeReviewItem({ sessionId: "a", reason: AttentionReason.TASK_COMPLETE, askSnippet: "x ".repeat(80) });
    const { rerender } = render(<AskPanel item={long} nowMs={NOW_MS} />);
    const more = screen.getByTestId("ask-more");
    expect(more).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(more);
    expect(screen.getByTestId("ask-more")).toHaveAttribute("aria-expanded", "true");
    rerender(<AskPanel item={{ ...long, sessionId: "b" } as typeof long} nowMs={NOW_MS} />);
    expect(screen.getByTestId("ask-more")).toHaveAttribute("aria-expanded", "false");
  });

  it("shows the agent's last message under the Last message heading", () => {
    render(<AskPanel item={makeReviewItem({ reason: AttentionReason.TASK_COMPLETE, askSnippet: "All green. Merge it?" })} nowMs={NOW_MS} />);
    expect(screen.getByTestId("queue-ask-panel")).toHaveTextContent("Last message");
    expect(screen.getByTestId("ask-text")).toHaveTextContent("All green. Merge it?");
  });

  it("says plainly when the item carries no ask text", () => {
    render(<AskPanel item={makeReviewItem({ reason: AttentionReason.STALE, context: "" })} nowMs={NOW_MS} />);
    expect(screen.getByTestId("ask-text")).toHaveTextContent(/No details recorded/);
  });
});

describe("QueueTerminalState", () => {
  afterEach(() => clearTerminalConnectionStatus("s1"));

  it("offers Open terminal before the terminal is asked for, and says no stream is open", () => {
    const onOpen = jest.fn();
    render(<QueueTerminalState sessionId="s1" opened={false} onOpen={onOpen} />);
    fireEvent.click(screen.getByTestId("queue-open-terminal"));
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/No stream is open/)).toBeInTheDocument();
  });

  it("reads Connecting, then Terminal unavailable with a Retry that calls the terminal's own retry", () => {
    const retry = jest.fn();
    const { rerender } = render(<QueueTerminalState sessionId="s1" opened onOpen={jest.fn()} />);
    expect(screen.queryByText(/Connecting/)).toBeNull();
    setTerminalConnectionStatus("s1", "connecting", retry);
    rerender(<QueueTerminalState sessionId="s1" opened onOpen={jest.fn()} />);
    expect(screen.getByText(/Connecting terminal/)).toBeInTheDocument();
    setTerminalConnectionStatus("s1", "failed", retry);
    rerender(<QueueTerminalState sessionId="s1" opened onOpen={jest.fn()} />);
    expect(screen.getByText("Terminal unavailable")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("queue-terminal-retry"));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("stays silent once connected", () => {
    setTerminalConnectionStatus("s1", "connected", jest.fn());
    render(<QueueTerminalState sessionId="s1" opened onOpen={jest.fn()} />);
    expect(screen.getByTestId("queue-terminal-state")).toBeEmptyDOMElement();
  });
});

describe("QueueTerminalState focus", () => {
  it("moves focus to the status strip when Open terminal is pressed and the button unmounts", () => {
    const Harness = () => {
      const [opened, setOpened] = React.useState(false);
      return <QueueTerminalState sessionId="s1" opened={opened} onOpen={() => setOpened(true)} />;
    };
    render(<Harness />);
    const btn = screen.getByTestId("queue-open-terminal");
    btn.focus();
    fireEvent.click(btn);
    expect(screen.getByTestId("queue-terminal-state")).toHaveFocus();
  });
});

describe("AskPanel truncated command", () => {
  it("warns that a cut-off approval command is not the whole command", () => {
    render(<AskPanel item={makeApprovalItem("s7", {}, { askSnippet: `${"x".repeat(159)}…` })} nowMs={NOW_MS} />);
    expect(screen.getByTestId("ask-truncated")).toHaveTextContent("Cut off");
  });

  it("shows no warning for a complete command", () => {
    render(<AskPanel item={approval} nowMs={NOW_MS} />);
    expect(screen.queryByTestId("ask-truncated")).toBeNull();
  });
});

describe("QueueDecisionActions with the terminal unavailable", () => {
  const api = (over: Partial<QueueDecisionApi> = {}): QueueDecisionApi => ({
    gate: { blocked: false }, phase: { phase: "idle" }, onApprove: jest.fn(), onDeny: jest.fn(), onSkip: jest.fn(), onRetry: jest.fn(), ...over,
  });

  it("keeps Approve clickable next to a failed terminal", () => {
    const a = api();
    setTerminalConnectionStatus("s1", "failed", jest.fn());
    render(<><QueueTerminalState sessionId="s1" opened onOpen={jest.fn()} /><QueueDecisionActions item={approval} api={a} /></>);
    fireEvent.click(screen.getByTestId("queue-approve-s1"));
    expect(a.onApprove).toHaveBeenCalledTimes(1);
    clearTerminalConnectionStatus("s1");
  });

  it("disables Approve and Deny with the reason while offline, but leaves Skip-style actions alone", () => {
    render(<QueueDecisionActions item={approval} api={api({ gate: { blocked: true, reason: COPY.needsConnection } })} />);
    expect(screen.getByTestId("queue-approve-s1")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-deny-s1")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent(COPY.needsConnection);
    expect(screen.getByTestId("queue-approve-s1")).toHaveAttribute("aria-describedby", screen.getByTestId("queue-decision-note").id);
  });

  it("ignores a second click while the first send is pending", () => {
    const a = api({ phase: { phase: "pending" } });
    render(<QueueDecisionActions item={approval} api={a} />);
    fireEvent.click(screen.getByTestId("queue-approve-s1"));
    expect(a.onApprove).not.toHaveBeenCalled();
  });

  it("keeps a blocked Approve focusable and inert, with the reason as its description", () => {
    const a = api({ gate: { blocked: true, reason: COPY.needsConnection } });
    render(<QueueDecisionActions item={approval} api={a} />);
    const approve = screen.getByTestId("queue-approve-s1");
    expect(approve).not.toBeDisabled();
    approve.focus();
    expect(approve).toHaveFocus();
    fireEvent.click(approve);
    fireEvent.click(screen.getByTestId("queue-deny-s1"));
    expect(a.onApprove).not.toHaveBeenCalled();
    expect(a.onDeny).not.toHaveBeenCalled();
  });

  it("blocks a double submit while sending and offers Retry after a failure", () => {
    const a = api({ phase: { phase: "pending" } });
    const { rerender } = render(<QueueDecisionActions item={approval} api={a} />);
    expect(screen.getByTestId("queue-approve-s1")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("queue-decision-note")).toHaveTextContent("Sending");
    const failed = api({ phase: { phase: "failed", message: COPY.couldNotSend } });
    rerender(<QueueDecisionActions item={approval} api={failed} />);
    fireEvent.click(screen.getByText("Retry"));
    expect(failed.onRetry).toHaveBeenCalled();
  });

  it("offers only Skip for a non-approval item", () => {
    const a = api();
    render(<QueueDecisionActions item={makeReviewItem({ sessionId: "s5" })} api={a} />);
    expect(screen.queryByTestId("queue-approve-s5")).toBeNull();
    fireEvent.click(screen.getByTestId("queue-skip-s5"));
    expect(a.onSkip).toHaveBeenCalled();
  });
});

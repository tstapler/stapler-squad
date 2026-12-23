/**
 * Queue detail (review_queue_dense_layout) inside SessionDetailView: compact header, ask panel, tray and an
 * on-demand terminal; and the legacy header untouched when no queueDetail is passed.
 */
import "./sessionDetailViewBaseMocks";
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { SessionDetailView } from "../SessionDetailView";
import type { useSessionActions } from "@/lib/hooks/useSessionActions";
import { SessionStatus, InstanceType, type Session } from "@/gen/session/v1/types_pb";
import { installConsoleErrorSilencer } from "./sessionDetailViewTestFixtures";

jest.mock("@/lib/hooks/useWorkflows", () => require("./sessionDetailViewTestFixtures").mockUseWorkflowsEmpty());

installConsoleErrorSilencer();

import { AttentionReason } from "@/gen/session/v1/types_pb";
import type { QueueDetailConfig } from "../queue/queueDetail";
import { makeApprovalItem, makeReviewItem } from "../queue/__tests__/queueFixtures";

function makeSession() {
  return {
    id: "s1", title: "Session One", status: SessionStatus.RUNNING, instanceType: InstanceType.MANAGED,
    path: "/workspace/s1", workingDir: "/workspace/s1", branch: "main", program: "claude", tags: [],
  } as unknown as Session;
}

const decisions = { gate: { blocked: false }, phase: { phase: "idle" as const }, onApprove: jest.fn(), onDeny: jest.fn(), onSkip: jest.fn(), onRetry: jest.fn() };
const config = (over: Partial<QueueDetailConfig> = {}): QueueDetailConfig => ({
  mode: "ask", item: makeApprovalItem("s1"), decisions, onOpenTerminal: jest.fn(), ...over,
});

function renderDetail(queueDetail?: QueueDetailConfig, props: Record<string, unknown> = {}) {
  const session = makeSession();
  const actions = { resume: jest.fn(), pause: jest.fn() } as unknown as ReturnType<typeof useSessionActions>;
  return render(
    <SessionDetailView session={session} allSessions={[session]} actions={actions} onClose={() => {}} initialTab="terminal"
      queueDetail={queueDetail} showNavigation onNext={jest.fn()} onPrevious={jest.fn()} queuePosition={2} queueTotal={5} {...props} />
  );
}

describe("SessionDetailView queue detail", () => {
  it("without queueDetail keeps the legacy header and mounts the terminal (flag off identity)", () => {
    renderDetail(undefined);
    expect(screen.getByTestId("terminal-output")).toBeInTheDocument();
    expect(screen.queryByTestId("queue-ask-panel")).toBeNull();
    expect(screen.queryByTestId("queue-toggle-tabs")).toBeNull();
  });

  it("ask-first paints the ask panel and mounts no terminal until Open terminal", () => {
    const onOpenTerminal = jest.fn();
    renderDetail(config({ mode: "ask", onOpenTerminal }));
    expect(screen.getByTestId("queue-ask-panel")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-output")).toBeNull();
    fireEvent.click(screen.getByTestId("queue-open-terminal"));
    expect(onOpenTerminal).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("terminal-output")).toBeInTheDocument();
    expect(screen.queryByTestId("queue-open-terminal")).toBeNull();
  });

  it("collapses the terminal tab content while ask-first has no terminal, then gives the terminal its space", () => {
    const { container } = renderDetail(config({ mode: "ask" }));
    const terminalPanel = () => container.querySelector<HTMLElement>('[role="tabpanel"][aria-labelledby="tab-terminal"]');
    expect(terminalPanel()).toHaveStyle({ display: "none" });
    fireEvent.click(screen.getByTestId("queue-open-terminal"));
    expect(terminalPanel()).toHaveStyle({ display: "flex" });
  });

  it.each(["terminal", "split"] as const)("%s mode shows the ask and the terminal in the first frame", (mode) => {
    renderDetail(config({ mode, item: makeReviewItem({ sessionId: "s1", reason: AttentionReason.STALE }) }));
    expect(screen.getByTestId("queue-ask-panel")).toBeInTheDocument();
    expect(screen.getByTestId("terminal-output")).toBeInTheDocument();
  });

  it("uses the compact header with Item N of M and hides the tab band until Details", () => {
    renderDetail(config());
    expect(screen.getByTestId("queue-position")).toHaveTextContent("Item 2 of 5");
    expect(screen.getByTestId("tab-band")).toHaveStyle({ height: "0px", visibility: "hidden" });
    fireEvent.click(screen.getByTestId("queue-toggle-tabs"));
    expect(screen.getByTestId("tab-band")).not.toHaveStyle({ visibility: "hidden" });
  });

  it("puts the phone tray (stepper and decisions) on narrow viewports and wires Approve in place", () => {
    const onApprove = jest.fn();
    renderDetail(config({ decisions: { ...decisions, onApprove } }));
    expect(screen.getByTestId("queue-action-tray")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("queue-approve-s1"));
    expect(onApprove).toHaveBeenCalledTimes(1);
  });

  it("keeps the session actions overflow reachable from the compact header", async () => {
    renderDetail(config());
    fireEvent.click(screen.getByTestId("more-actions-button"));
    expect(await screen.findByTestId("action-pause")).toBeInTheDocument();
  });
});

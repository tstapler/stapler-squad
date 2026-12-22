import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { DiagnoseSessionPanel } from "./DiagnoseSessionPanel";
import { WorkflowSuggestionsSection } from "./WorkflowSuggestionsSection";
import { DiagnoseResultCard } from "../DiagnoseResultCard";
import { classifySessionKind } from "@/lib/backlog/sessionKind";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import type { BacklogItem, LinkedSession } from "@/lib/hooks/useBacklogService";

jest.mock("@/lib/analytics", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({ useFeatureFlag: jest.fn() }));
const mockFlag = useFeatureFlag as jest.Mock;

function makeItem(overrides: Partial<BacklogItem> = {}): BacklogItem {
  return {
    id: "item-001",
    title: "Test item",
    status: "review",
    priority: 3,
    skipPlanning: false,
    skipReviewGate: false,
    autoSpawnSession: false,
    autoCreatePR: false,
    autoApprovePlan: false,
    planApproved: false,
    acCriteria: [],
    linkedSessions: [],
    statusEvents: [],
    progressNotes: [],
    activityNotes: [],
    totalEstimatedCostUsd: 0,
    ...overrides,
  };
}

function makeDiagnose(overrides: Partial<LinkedSession> = {}): LinkedSession {
  return {
    entityId: "e1",
    sessionId: "diag-uuid-1",
    role: "diagnose",
    estimatedCostUsd: 0.1234,
    startedAt: "2026-11-11T10:00:00Z",
    endedAt: "2026-11-11T10:05:00Z",
    ...overrides,
  };
}

beforeEach(() => mockFlag.mockReturnValue(true));

describe("classifySessionKind for diagnose", () => {
  it("returns diagnose for role diagnose regardless of sessionId", () => {
    expect(classifySessionKind({ role: "diagnose", sessionId: "diag-uuid-1" })).toBe("diagnose");
  });
});

describe("DiagnoseSessionPanel", () => {
  it("renders outcome badge, summary, cost and a transcript link from the structured result", () => {
    const session = makeDiagnose({ diagnoseResult: { outcome: "NOTE_ONLY", summary: "Stalled on CI." } });
    render(<DiagnoseSessionPanel session={session} item={makeItem()} />);
    expect(screen.getByTestId("diagnose-outcome-badge")).toHaveTextContent("NOTE_ONLY");
    expect(screen.getByText("Stalled on CI.")).toBeInTheDocument();
    expect(screen.getByText("$0.1234")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /View transcript/ })).toHaveAttribute("href", "/?session=diag-uuid-1");
  });

  it("links the filed bug when BUG_FILED", () => {
    const session = makeDiagnose({ diagnoseResult: { outcome: "BUG_FILED", summary: "s", filedItemId: "bug-9" } });
    render(<DiagnoseSessionPanel session={session} item={makeItem()} />);
    expect(screen.getByRole("link", { name: /View filed bug/ })).toHaveAttribute("href", expect.stringContaining("bug-9"));
  });

  it("falls back to the matching activity note when diagnoseResult is empty (old session)", () => {
    const item = makeItem({
      activityNotes: [
        { id: "n1", message: "Diagnosis result: NUDGED\n\nSent a redirect.", authorSessionUuid: "diag-uuid-1", authorSessionTitle: "t" },
      ],
    });
    render(<DiagnoseSessionPanel session={makeDiagnose()} item={item} />);
    expect(screen.getByTestId("diagnose-outcome-badge")).toHaveTextContent("NUDGED");
    expect(screen.getByText("Sent a redirect.")).toBeInTheDocument();
  });

  it("shows a plain status line when there is neither a result nor a note", () => {
    render(<DiagnoseSessionPanel session={makeDiagnose()} item={makeItem()} />);
    expect(screen.queryByTestId("diagnose-outcome-badge")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("No diagnosis result was recorded.");
    expect(screen.getByRole("link", { name: /View transcript/ })).toBeInTheDocument();
  });
});

describe("WorkflowSuggestionsSection", () => {
  const suggestion = (id: string, dismissed = false) => ({
    suggestionId: id,
    actionType: "transition_status",
    recommendation: `Move back to ready ${id}`,
    targetStatus: "",
    sessionUuid: "diag-uuid-1",
    dismissed,
  });

  it("calls onDismiss and removes the card", async () => {
    const onDismiss = jest.fn().mockResolvedValue(true);
    render(<WorkflowSuggestionsSection item={makeItem({ workflowSuggestions: [suggestion("s1")] })} onDismiss={onDismiss} />);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    await waitFor(() => expect(screen.queryByTestId("workflow-suggestion-card")).not.toBeInTheDocument());
    expect(onDismiss).toHaveBeenCalledWith("item-001", "s1");
  });

  it("keeps the card and shows an error when dismiss fails", async () => {
    const onDismiss = jest.fn().mockRejectedValue(new Error("boom"));
    render(<WorkflowSuggestionsSection item={makeItem({ workflowSuggestions: [suggestion("s1")] })} onDismiss={onDismiss} />);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByTestId("workflow-suggestion-card")).toBeInTheDocument();
  });

  it("hides already-dismissed suggestions and renders nothing when none are active", () => {
    const { container } = render(
      <WorkflowSuggestionsSection item={makeItem({ workflowSuggestions: [suggestion("s1", true)] })} onDismiss={jest.fn()} />
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing when the diagnose-session-panel flag is off", () => {
    mockFlag.mockReturnValue(false);
    const { container } = render(
      <WorkflowSuggestionsSection item={makeItem({ workflowSuggestions: [suggestion("s1")] })} onDismiss={jest.fn()} />
    );
    expect(container).toBeEmptyDOMElement();
  });
});

describe("DiagnoseResultCard", () => {
  it("links to the authoring session when a uuid is given", () => {
    render(<DiagnoseResultCard message={"Diagnosis result: NO_ACTION\n\nAll fine."} sessionUuid="diag-uuid-1" />);
    expect(screen.getByRole("link", { name: /View session/ })).toHaveAttribute("href", "/?session=diag-uuid-1");
  });

  it("omits the link without a uuid", () => {
    render(<DiagnoseResultCard message={"Diagnosis result: NO_ACTION\n\nAll fine."} />);
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });
});

describe("WorkflowSuggestionsSection apply flow", () => {
  const actionable = (overrides = {}) => ({
    suggestionId: "s1",
    actionType: "transition_status",
    recommendation: "All criteria pass; close it out.",
    targetStatus: "done",
    sessionUuid: "diag-uuid-1",
    dismissed: false,
    ...overrides,
  });
  const renderSection = (suggestions: unknown[], props: Record<string, unknown> = {}) => {
    const onDismiss = jest.fn().mockResolvedValue(undefined);
    const onTransitionStatus = jest.fn().mockResolvedValue(makeItem());
    const onArchiveItem = jest.fn().mockResolvedValue(true);
    render(
      <WorkflowSuggestionsSection
        item={makeItem({ workflowSuggestions: suggestions as BacklogItem["workflowSuggestions"] })}
        onDismiss={onDismiss}
        onTransitionStatus={onTransitionStatus}
        onArchiveItem={onArchiveItem}
        {...props}
      />
    );
    return { onDismiss, onTransitionStatus, onArchiveItem };
  };

  it("shows Apply only for transition_status suggestions with a target status", () => {
    renderSection([actionable(), actionable({ suggestionId: "s2", targetStatus: "" }), actionable({ suggestionId: "s3", actionType: "operator_note" })]);
    expect(screen.getAllByRole("button", { name: "Apply" })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "Dismiss" })).toHaveLength(3);
  });

  it("omits Apply when the apply callbacks are not supplied", () => {
    render(<WorkflowSuggestionsSection item={makeItem({ workflowSuggestions: [actionable()] })} onDismiss={jest.fn()} />);
    expect(screen.queryByRole("button", { name: "Apply" })).not.toBeInTheDocument();
  });

  it("opens the confirm modal with the title, target status and recommendation, focusing Cancel", () => {
    renderSection([actionable()]);
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveTextContent("Test item");
    expect(dialog).toHaveTextContent("done");
    expect(dialog).toHaveTextContent("All criteria pass; close it out.");
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  });

  it("confirming transitions with CAS preconditions, then dismisses the suggestion", async () => {
    const { onDismiss, onTransitionStatus } = renderSection([actionable()]);
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    await waitFor(() => expect(screen.queryByTestId("workflow-suggestion-card")).not.toBeInTheDocument());
    expect(onTransitionStatus).toHaveBeenCalledWith("item-001", "done", { expectedStatus: "review", expectedUpdatedAt: undefined });
    expect(onDismiss).toHaveBeenCalledWith("item-001", "s1");
  });

  it("routes an archived target through onArchiveItem, not transitionStatus", async () => {
    const { onArchiveItem, onTransitionStatus } = renderSection([actionable({ targetStatus: "archived" })]);
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Archive" }));
    await waitFor(() => expect(onArchiveItem).toHaveBeenCalledWith("item-001"));
    expect(onTransitionStatus).not.toHaveBeenCalled();
  });

  it("keeps the modal open with an inline error and does not dismiss when the RPC fails; retry works", async () => {
    const { onDismiss, onTransitionStatus } = renderSection([actionable()]);
    onTransitionStatus.mockRejectedValueOnce(new Error("failed precondition: expected_status mismatch"));
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("already changed");
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    expect(onDismiss).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    await waitFor(() => expect(onDismiss).toHaveBeenCalledWith("item-001", "s1"));
  });

  it("closes the modal and hides the card even when the post-apply dismiss rejects", async () => {
    const { onDismiss } = renderSection([actionable()]);
    onDismiss.mockRejectedValue(new Error("dismiss failed"));
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(screen.queryByTestId("workflow-suggestion-card")).not.toBeInTheDocument();
    expect(onDismiss).toHaveBeenCalledTimes(2);
  });

  it("keeps the modal open with an error and does not dismiss when the transition silently returns null", async () => {
    const { onDismiss, onTransitionStatus } = renderSection([actionable()]);
    onTransitionStatus.mockResolvedValueOnce(null);
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not apply the status change.");
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("hides Apply when the item is already at the target status", () => {
    renderSection([actionable({ targetStatus: "review" })]);
    expect(screen.queryByRole("button", { name: "Apply" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeInTheDocument();
  });

  it("cancel closes the modal without calling any RPC", () => {
    const { onTransitionStatus, onDismiss } = renderSection([actionable()]);
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(onTransitionStatus).not.toHaveBeenCalled();
    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("is not dismissible with Escape while the RPC is in flight", async () => {
    const { onTransitionStatus } = renderSection([actionable()]);
    let release: () => void = () => {};
    onTransitionStatus.mockReturnValueOnce(new Promise((r) => (release = () => r(makeItem()))));
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    release();
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  });
});

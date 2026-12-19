import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { WorkflowProtoSchema } from "@/gen/session/v1/session_pb";
import { WorkflowsPanel } from "./WorkflowsPanel";

const push = jest.fn();
const runWorkflow = jest.fn();

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ push, replace: jest.fn(), back: jest.fn() }),
}));
jest.mock("@/lib/contexts/AnalyticsContext", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));
jest.mock("@/lib/hooks/useSessionService", () => ({
  useSessionService: () => ({ runWorkflow, listSessionsByWorkflow: jest.fn().mockResolvedValue([]), archiveWorkflowSessions: jest.fn(), deleteWorkflowFailedSessions: jest.fn() }),
}));

const mockWorkflows = [
  create(WorkflowProtoSchema, { id: "wf-input", slug: "with-input", name: "With Input", command: "plan {{input}}" }),
  create(WorkflowProtoSchema, { id: "wf-plain", slug: "plain", name: "Plain", command: "do the thing" }),
];
jest.mock("@/lib/hooks/useWorkflows", () => ({
  useWorkflows: () => ({
    workflows: mockWorkflows,
    loading: false,
    error: null,
    createWorkflow: jest.fn(),
    updateWorkflow: jest.fn(),
    deleteWorkflow: jest.fn(),
    refresh: jest.fn(),
  }),
}));

function runButtonFor(name: string) {
  const row = screen.getByText(name).closest("tr") as HTMLElement;
  return row.querySelector("button") as HTMLButtonElement;
}

describe("WorkflowsPanel run", () => {
  beforeEach(() => {
    push.mockClear();
    runWorkflow.mockReset().mockResolvedValue("sess-1");
  });

  it("runs a workflow without {{input}} immediately, with no dialog", async () => {
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor("Plain"));
    await waitFor(() =>
      expect(runWorkflow).toHaveBeenCalledWith({ id: "wf-plain", arg: undefined, attachmentPaths: undefined }, expect.anything())
    );
    expect(screen.queryByTestId("workflow-run-dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(push).toHaveBeenCalledWith("/?session=sess-1"));
  });

  it("opens the Run dialog for a workflow with {{input}} and runs with the entered input", async () => {
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor("With Input"));
    expect(runWorkflow).not.toHaveBeenCalled();
    expect(screen.getByTestId("workflow-run-dialog")).toBeInTheDocument();

    fireEvent.change(screen.getByTestId("workflow-run-input"), { target: { value: "a shed" } });
    fireEvent.click(screen.getByTestId("workflow-run-submit"));

    await waitFor(() =>
      expect(runWorkflow).toHaveBeenCalledWith({ id: "wf-input", arg: "a shed", attachmentPaths: [] }, expect.anything())
    );
    await waitFor(() => expect(push).toHaveBeenCalledWith("/?session=sess-1"));
    await waitFor(() => expect(screen.queryByTestId("workflow-run-dialog")).not.toBeInTheDocument());
  });

  it("keeps the dialog open when the run fails", async () => {
    runWorkflow.mockResolvedValue(null);
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor("With Input"));
    fireEvent.click(screen.getByTestId("workflow-run-submit"));
    await waitFor(() => expect(runWorkflow).toHaveBeenCalled());
    expect(push).not.toHaveBeenCalled();
    expect(screen.getByTestId("workflow-run-dialog")).toBeInTheDocument();
  });

  it.each(["Plain", "With Input"])("shows why running %s failed", async (workflow) => {
    runWorkflow.mockImplementation(async (_req, options) => {
      options?.onFailure?.(new Error("target directory does not exist"));
      return null;
    });
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor(workflow));
    if (workflow === "With Input") fireEvent.click(screen.getByTestId("workflow-run-submit"));
    const alert = await screen.findByTestId("workflow-run-error");
    expect(alert).toHaveTextContent("target directory does not exist");
    expect(alert).toHaveAttribute("role", "alert");
  });

  it("keeps one workflow's run error out of another's dialog", async () => {
    let fail = () => {};
    runWorkflow.mockImplementation(
      (_req, options) =>
        new Promise((resolve) => {
          fail = () => {
            options?.onFailure?.(new Error("boom"));
            resolve(null);
          };
        }),
    );
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor("Plain"));
    fireEvent.click(runButtonFor("With Input"));
    await act(async () => fail());
    expect(screen.queryByTestId("workflow-run-error")).not.toBeInTheDocument();

    fireEvent.keyDown(screen.getByTestId("workflow-run-overlay"), { key: "Escape" });
    expect(screen.getByTestId("workflow-run-error")).toHaveTextContent("Could not run Plain: boom");
  });

  it("drops an earlier run error when a Run dialog opens", async () => {
    runWorkflow.mockImplementation(async (_req, options) => {
      options?.onFailure?.(new Error("boom"));
      return null;
    });
    render(<WorkflowsPanel />);
    fireEvent.click(runButtonFor("Plain"));
    await screen.findByTestId("workflow-run-error");

    fireEvent.click(runButtonFor("With Input"));
    expect(screen.queryByTestId("workflow-run-error")).not.toBeInTheDocument();
  });
});

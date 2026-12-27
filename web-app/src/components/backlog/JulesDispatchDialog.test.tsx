/**
 * Story 3.2.1 (google-jules-integration): JulesDispatchDialog — branch
 * prefill, first-use egress confirmation gating, and the shared
 * ModalFrame focus/dismissal wiring.
 */

import React, { useRef, useState } from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import { JulesDispatchDialog } from "./JulesDispatchDialog";
import type { AcCriterion } from "@/lib/hooks/useBacklogService";

const dispatchToJules = jest.fn();
const confirmEgressConsent = jest.fn();

jest.mock("@connectrpc/connect", () => {
  const actual = jest.requireActual("@connectrpc/connect");
  return {
    ...actual,
    createClient: () => ({
      dispatchToJules: (...args: unknown[]) => dispatchToJules(...args),
      confirmEgressConsent: (...args: unknown[]) => confirmEgressConsent(...args),
    }),
  };
});
jest.mock("@connectrpc/connect-web", () => ({
  createConnectTransport: jest.fn().mockReturnValue({}),
}));
jest.mock("@/lib/config", () => ({
  getApiBaseUrl: () => "http://localhost:8543",
  createAuthInterceptor: () => (next: unknown) => next,
}));
jest.mock("./JulesDispatchDialog.css", () => {
  return new Proxy({}, { get: (_target, prop) => (typeof prop === "string" ? prop : "") });
});

const AC_CRITERIA: AcCriterion[] = [{ index: 0, text: "Fix the flaky poller test", status: "pending" }];
const REPO_PATH = "/home/tstapler/code/github.com/tstapler/stapler-squad";

function Harness({
  initialBranch = "backlog/fix-flaky-poller-test",
  egressAcknowledged = false,
  needsBranchCreation = false,
}: {
  needsBranchCreation?: boolean;
  initialBranch?: string;
  egressAcknowledged?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement | null>(null);

  return (
    <div>
      <button
        data-testid="dispatch-opener"
        onClick={(e) => {
          triggerRef.current = e.currentTarget;
          setOpen(true);
        }}
      >{/* analytics-exempt */}
        Dispatch to Jules
      </button>
      {open && (
        <JulesDispatchDialog
          itemId="item-1"
          itemTitle="Fix flaky poller test"
          acCriteria={AC_CRITERIA}
          repoPath={REPO_PATH}
          initialBranch={initialBranch}
          needsBranchCreation={needsBranchCreation}
          egressAcknowledged={egressAcknowledged}
          onClose={() => setOpen(false)}
          triggerRef={triggerRef}
        />
      )}
    </div>
  );
}

async function openDialog(
  props: { initialBranch?: string; egressAcknowledged?: boolean; needsBranchCreation?: boolean } = {},
) {
  render(<Harness {...props} />);
  fireEvent.click(screen.getByTestId("dispatch-opener"));
  await waitFor(() => expect(screen.getByRole("dialog")).toBeInTheDocument());
}

describe("JulesDispatchDialog", () => {
  beforeEach(() => {
    dispatchToJules.mockReset();
    confirmEgressConsent.mockReset();
  });

  it("pre-fills the Branch field with the item's most recent non-empty worktree_branch and keeps it editable", async () => {
    await openDialog({ initialBranch: "backlog/fix-flaky-poller-test" });

    const branchInput = screen.getByTestId("jules-dispatch-branch") as HTMLInputElement;
    expect(branchInput.value).toBe("backlog/fix-flaky-poller-test");

    fireEvent.change(branchInput, { target: { value: "backlog/some-other-branch" } });
    expect(branchInput.value).toBe("backlog/some-other-branch");
  });

  it("disables Dispatch until the named-repo egress checkbox is checked for an unacknowledged repo", async () => {
    await openDialog({ egressAcknowledged: false });

    // Branch + prompt are already prefilled by the harness's defaults.
    const dispatchButton = screen.getByTestId("jules-dispatch-submit");
    expect(dispatchButton).toBeDisabled();

    const checkbox = screen.getByTestId("jules-dispatch-egress-checkbox");
    fireEvent.click(checkbox);

    expect(dispatchButton).toBeEnabled();
  });

  it("omits the egress confirmation block when the repo is already acknowledged", async () => {
    await openDialog({ egressAcknowledged: true });

    expect(screen.queryByTestId("jules-dispatch-egress-block")).not.toBeInTheDocument();
    expect(screen.queryByTestId("jules-dispatch-egress-checkbox")).not.toBeInTheDocument();

    // Dispatch enables on branch+prompt alone, no checkbox required.
    expect(screen.getByTestId("jules-dispatch-submit")).toBeEnabled();
  });

  it("shows the pushed-branch helper text on focus and keeps Dispatch disabled for an empty branch", async () => {
    await openDialog({ initialBranch: "", egressAcknowledged: true });

    const branchInput = screen.getByTestId("jules-dispatch-branch");
    fireEvent.focus(branchInput);

    expect(
      screen.getByText(
        "Jules starts from a branch already pushed to GitHub — local-only branches won't work."
      )
    ).toBeInTheDocument();
    expect(screen.getByTestId("jules-dispatch-submit")).toBeDisabled();
  });

  it("starts focus in the dialog, keeps it there, and returns it to the opening button on close", async () => {
    await openDialog({ egressAcknowledged: true });

    expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement);
    expect(document.activeElement).toBe(screen.getByTestId("jules-dispatch-branch"));

    screen.getByTestId("dispatch-opener").focus();
    await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));

    fireEvent.click(screen.getByTestId("jules-dispatch-cancel"));

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId("dispatch-opener")));
  });

  it("closes on Escape and on a backdrop press when idle", async () => {
    await openDialog({ egressAcknowledged: true });
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    fireEvent.click(screen.getByTestId("dispatch-opener"));
    await waitFor(() => expect(screen.getByRole("dialog")).toBeInTheDocument());
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(screen.getByTestId("jules-dispatch-overlay"));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("ignores Escape and backdrop presses while a dispatch is in flight", async () => {
    dispatchToJules.mockReturnValue(new Promise(() => {}));
    await openDialog({ egressAcknowledged: true });
    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));
    await waitFor(() => expect(screen.getByTestId("jules-dispatch-submit")).toHaveTextContent("Dispatching"));

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(screen.getByTestId("jules-dispatch-overlay"));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("calls dispatchToJules with the trimmed payload and closes the dialog on success when egress is already acknowledged", async () => {
    dispatchToJules.mockResolvedValue({});
    const onClose = jest.fn();

    render(
      <JulesDispatchDialog
        itemId="item-42"
        itemTitle="Fix flaky poller test"
        acCriteria={AC_CRITERIA}
        repoPath={REPO_PATH}
        initialBranch="backlog/fix-flaky-poller-test"
        egressAcknowledged={true}
        onClose={onClose}
      />
    );

    fireEvent.change(screen.getByTestId("jules-dispatch-branch"), {
      target: { value: "  backlog/fix-flaky-poller-test  " },
    });
    fireEvent.change(screen.getByTestId("jules-dispatch-prompt"), {
      target: { value: "  Fix the flaky poller  " },
    });

    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    await waitFor(() =>
      expect(dispatchToJules).toHaveBeenCalledWith({
        itemId: "item-42",
        branch: "backlog/fix-flaky-poller-test",
        createBranchIfMissing: false,
        prompt: "Fix the flaky poller",
      }, { timeoutMs: 90_000 })
    );
    expect(confirmEgressConsent).not.toHaveBeenCalled();
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it("calls confirmEgressConsent before dispatchToJules when egress hasn't been acknowledged yet", async () => {
    const callOrder: string[] = [];
    confirmEgressConsent.mockImplementation(async () => {
      callOrder.push("confirmEgressConsent");
      return {};
    });
    dispatchToJules.mockImplementation(async () => {
      callOrder.push("dispatchToJules");
      return {};
    });
    const onClose = jest.fn();

    render(
      <JulesDispatchDialog
        itemId="item-1"
        itemTitle="Fix flaky poller test"
        acCriteria={AC_CRITERIA}
        repoPath={REPO_PATH}
        initialBranch="backlog/fix-flaky-poller-test"
        egressAcknowledged={false}
        onClose={onClose}
      />
    );

    fireEvent.click(screen.getByTestId("jules-dispatch-egress-checkbox"));
    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    await waitFor(() => expect(dispatchToJules).toHaveBeenCalled());
    expect(confirmEgressConsent).toHaveBeenCalledWith({ repoPath: REPO_PATH });
    expect(callOrder).toEqual(["confirmEgressConsent", "dispatchToJules"]);
  });

  it("shows an error message and keeps the dialog open when dispatchToJules rejects", async () => {
    dispatchToJules.mockRejectedValue(new Error("dispatch failed"));
    const onClose = jest.fn();

    render(
      <JulesDispatchDialog
        itemId="item-1"
        itemTitle="Fix flaky poller test"
        acCriteria={AC_CRITERIA}
        repoPath={REPO_PATH}
        initialBranch="backlog/fix-flaky-poller-test"
        egressAcknowledged={true}
        onClose={onClose}
      />
    );

    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    await waitFor(() =>
      expect(screen.getByTestId("jules-dispatch-error")).toHaveTextContent("dispatch failed")
    );
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("shows an error message and keeps the dialog open when confirmEgressConsent rejects", async () => {
    confirmEgressConsent.mockRejectedValue(new Error("consent failed"));
    const onClose = jest.fn();

    render(
      <JulesDispatchDialog
        itemId="item-1"
        itemTitle="Fix flaky poller test"
        acCriteria={AC_CRITERIA}
        repoPath={REPO_PATH}
        initialBranch="backlog/fix-flaky-poller-test"
        egressAcknowledged={false}
        onClose={onClose}
      />
    );

    fireEvent.click(screen.getByTestId("jules-dispatch-egress-checkbox"));
    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    await waitFor(() =>
      expect(screen.getByTestId("jules-dispatch-error")).toHaveTextContent("consent failed")
    );
    expect(dispatchToJules).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("explains the new branch, sends the renamed one with createBranchIfMissing, and confirms what was created", async () => {
    dispatchToJules.mockResolvedValue({ createdBranch: "jules/renamed" });
    await openDialog({ initialBranch: "jules/item-1", needsBranchCreation: true, egressAcknowledged: true });

    expect(screen.getByTestId("jules-dispatch-new-branch")).toHaveTextContent("default branch");
    expect(screen.getByTestId("jules-dispatch-branch")).toHaveValue("jules/item-1");
    fireEvent.change(screen.getByTestId("jules-dispatch-branch"), { target: { value: "jules/renamed" } });
    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    expect(await screen.findByTestId("jules-dispatch-success")).toHaveTextContent(
      "Branch jules/renamed was created and Jules is now running.",
    );
    expect(dispatchToJules).toHaveBeenCalledWith(
      expect.objectContaining({ branch: "jules/renamed", createBranchIfMissing: true }),
      { timeoutMs: 90_000 },
    );
    fireEvent.click(screen.getByTestId("jules-dispatch-done"));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("shows the server's write-access message when branch creation is refused", async () => {
    const message =
      "Jules branch creation requires write access to the repository. Check your GitHub token's permissions.";
    dispatchToJules.mockRejectedValue(new ConnectError(message, Code.PermissionDenied));
    await openDialog({ needsBranchCreation: true, egressAcknowledged: true });

    fireEvent.click(screen.getByTestId("jules-dispatch-submit"));

    expect(await screen.findByTestId("jules-dispatch-error")).toHaveTextContent(message);
  });

  it("says why the item cannot be dispatched and never enables submit", () => {
    render(
      <JulesDispatchDialog
        itemId="item-1"
        itemTitle="Fix flaky poller test"
        acCriteria={AC_CRITERIA}
        repoPath={REPO_PATH}
        initialBranch="jules/item-1"
        blockedReason="Approve this item's plan first."
        egressAcknowledged={true}
        onClose={jest.fn()}
      />,
    );

    expect(screen.getByTestId("jules-dispatch-blocked")).toHaveTextContent("Approve this item's plan first.");
    expect(screen.getByTestId("jules-dispatch-submit")).toBeDisabled();
  });
});

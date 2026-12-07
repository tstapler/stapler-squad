import { render, screen, fireEvent } from "@testing-library/react";
import type { Session } from "@/gen/session/v1/types_pb";
import type { LeafPane } from "@/lib/pane/paneTypes";
import { WorkspaceSessionSwitcher } from "../WorkspaceSessionSwitcher";

jest.mock("@/styles/pane/mobilePaneTabStrip.css", () =>
  new Proxy({}, { get: (_t, k) => String(k) }),
);

const leaf = (id: string, sessionId: string | null, viewKind: LeafPane["viewKind"] = "session-detail"): LeafPane => ({
  type: "leaf", id, viewKind, sessionId, activeTab: "terminal",
});
const sess = (id: string, title: string, branch = "main") => ({ id, title, branch, program: "claude", category: "" }) as unknown as Session;

const leaves = [leaf("l0", null, "session-list"), leaf("p1", "s1"), leaf("p2", "s2"), leaf("p3", "missing")];
const sessions = [sess("s1", "design-docs"), sess("s2", "stapler-squad-3", "feat/x")];

function setup() {
  const onPick = jest.fn();
  const onClose = jest.fn();
  render(<WorkspaceSessionSwitcher leaves={leaves} focusedPaneId="p1" sessions={sessions} onPick={onPick} onClose={onClose} />);
  return { onPick, onClose };
}

describe("WorkspaceSessionSwitcher", () => {
  it("lists only panes with a resolvable session, not the session list pane", () => {
    setup();
    expect(screen.getAllByTestId("workspace-session-option")).toHaveLength(2);
  });

  it("filters by title or branch and picks by pane id", () => {
    const { onPick } = setup();
    fireEvent.change(screen.getByLabelText("Search sessions in this workspace"), { target: { value: "feat/x" } });
    const options = screen.getAllByTestId("workspace-session-option");
    expect(options).toHaveLength(1);
    fireEvent.click(options[0]);
    expect(onPick).toHaveBeenCalledWith("p2");
  });

  it("shows an empty state when nothing matches", () => {
    setup();
    fireEvent.change(screen.getByLabelText("Search sessions in this workspace"), { target: { value: "zzz" } });
    expect(screen.getByText(/No sessions match/)).toBeInTheDocument();
  });

  it("Enter picks the first match", () => {
    const { onPick } = setup();
    fireEvent.keyDown(screen.getByLabelText("Search sessions in this workspace"), { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith("p1");
  });
});

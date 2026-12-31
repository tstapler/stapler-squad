import { render, screen, fireEvent, act } from "@testing-library/react";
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
  it("is a labelled modal sheet that focuses the search box, closes once on Escape and on a backdrop press", async () => {
    const { onClose } = setup();
    const dialog = screen.getByRole("dialog", { name: "Workspace sessions" });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(dialog).toHaveAttribute("data-testid", "workspace-session-switcher");
    expect(document.activeElement).toBe(screen.getByLabelText("Search sessions in this workspace"));
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 0)));
    fireEvent.pointerDown(screen.getByTestId("workspace-session-switcher-backdrop"));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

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

  it("Enter picks the highlighted option (first by default)", () => {
    const { onPick } = setup();
    fireEvent.keyDown(screen.getByLabelText("Search sessions in this workspace"), { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith("p1");
  });

  it("ArrowDown/ArrowUp move aria-activedescendant and Enter opens it", () => {
    const { onPick } = setup();
    const input = screen.getByLabelText("Search sessions in this workspace");
    const options = screen.getAllByTestId("workspace-session-option");
    expect(input).toHaveAttribute("aria-activedescendant", options[0].id);

    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(input).toHaveAttribute("aria-activedescendant", options[1].id);
    expect(options[1]).toHaveAttribute("aria-selected", "true");

    fireEvent.keyDown(input, { key: "ArrowDown" }); // wraps
    expect(input).toHaveAttribute("aria-activedescendant", options[0].id);
    fireEvent.keyDown(input, { key: "ArrowUp" }); // wraps back
    expect(input).toHaveAttribute("aria-activedescendant", options[1].id);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith("p2");
  });

  it("leaves Home/End to the text caret", () => {
    setup();
    const input = screen.getByLabelText("Search sessions in this workspace");
    const options = screen.getAllByTestId("workspace-session-option");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(fireEvent.keyDown(input, { key: "Home" })).toBe(true); // not preventDefault-ed
    expect(fireEvent.keyDown(input, { key: "End" })).toBe(true);
    expect(input).toHaveAttribute("aria-activedescendant", options[1].id);
  });

  it("ignores Enter while an IME composition is active", () => {
    const { onPick } = setup();
    const input = screen.getByLabelText("Search sessions in this workspace");
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    expect(onPick).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith("p1");
  });

  it("ignores Safari's committing Enter (keyCode 229, isComposing false)", () => {
    const { onPick } = setup();
    const input = screen.getByLabelText("Search sessions in this workspace");
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    expect(onPick).not.toHaveBeenCalled();
  });

  it("exposes the search input as a combobox controlling the listbox", () => {
    setup();
    const input = screen.getByRole("combobox", { name: "Search sessions in this workspace" });
    expect(input).toHaveAttribute("aria-expanded", "true");
    expect(input).toHaveAttribute("aria-autocomplete", "list");
    fireEvent.change(input, { target: { value: "zzz" } });
    expect(input).toHaveAttribute("aria-expanded", "false");
  });

  it("scrolls the highlighted option into view when the arrow keys move it", () => {
    const scroll = jest.fn();
    Element.prototype.scrollIntoView = scroll;
    try {
      setup();
      const input = screen.getByLabelText("Search sessions in this workspace");
      const options = screen.getAllByTestId("workspace-session-option");
      scroll.mockClear();
      fireEvent.keyDown(input, { key: "ArrowDown" });
      expect(scroll.mock.contexts.at(-1)).toBe(options[1]);
    } finally {
      delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
    }
  });

  it("names the current pane for screen readers, separately from the highlighted row", () => {
    setup();
    const [first, second] = screen.getAllByTestId("workspace-session-option");
    expect(first).toHaveTextContent("current pane");
    expect(second).not.toHaveTextContent("current pane");
    expect(second).toHaveAttribute("aria-selected", "false");
  });

  it("announces the keyboard behavior via aria-describedby", () => {
    setup();
    const input = screen.getByLabelText("Search sessions in this workspace");
    const hint = document.getElementById(input.getAttribute("aria-describedby") ?? "");
    expect(hint?.textContent).toMatch(/Enter to open the highlighted session/);
  });

  it("traps Tab focus inside the dialog", () => {
    setup();
    const close = screen.getByRole("button", { name: "Close workspace sessions" });
    const input = screen.getByLabelText("Search sessions in this workspace");
    expect(document.activeElement).toBe(input);

    close.focus();
    fireEvent.keyDown(close, { key: "Tab" });
    expect(document.activeElement).toBe(input); // last -> first

    fireEvent.keyDown(input, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(close); // first -> last
  });
});

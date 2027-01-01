import { render, screen } from "@testing-library/react";
import axe from "axe-core";
import { QueueShortcutHelp } from "../QueueShortcutHelp";
import { DENSE_KEY_MAP } from "../queueKeyMap";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";

describe("QueueShortcutHelp", () => {
  beforeEach(() => localStorage.clear());

  it("says the single-character shortcuts can be turned off only while they are on", () => {
    const view = render(<QueueShortcutHelp />);
    expect(screen.getByTestId("queue-help-single-char-note")).toHaveTextContent("Settings");
    view.unmount();
    setSingleCharEnabled(false);
    render(<QueueShortcutHelp />);
    expect(screen.queryByTestId("queue-help-single-char-note")).not.toBeInTheDocument();
    expect(screen.queryByText("Show or hide this help")).not.toBeInTheDocument();
    expect(screen.queryByText(/^Next \/ previous item; questions/)).not.toBeInTheDocument();
    expect(screen.getByText("Undo the last skip while its notice is showing")).toBeInTheDocument();
  });

  it("lists every row of the dense key map", () => {
    render(<QueueShortcutHelp />);
    for (const row of DENSE_KEY_MAP) expect(screen.getByText(row.description)).toBeInTheDocument();
  });

  it("does not mention Needs you, which exists only with ask_owner on", () => {
    render(<QueueShortcutHelp />);
    expect(screen.queryByText(/Needs you/)).not.toBeInTheDocument();
    expect(screen.getByText("Next / previous item; questions and plans open in the backlog")).toBeInTheDocument();
  });

  it("does not advertise keys that are not bound: Enter-approve, Shift+Enter-deny, a/d/s/t, bare z", () => {
    const text = DENSE_KEY_MAP.map((r) => `${[r.keys].flat().join("+")} ${r.description}`).join("\n");
    expect(text).not.toMatch(/approve|deny/i);
    for (const letter of ["a", "d", "s", "t", "z"]) {
      expect(DENSE_KEY_MAP.some((r) => [r.keys].flat().some((k) => k === letter))).toBe(false);
    }
    expect(DENSE_KEY_MAP.some((r) => [r.keys].flat().includes("Z") && ![r.keys].flat().some((k) => /Ctrl|Cmd/.test(k)))).toBe(false);
  });

  it("has no axe violations", async () => {
    const { container } = render(<QueueShortcutHelp />);
    const results = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(results.violations).toEqual([]);
  });
});

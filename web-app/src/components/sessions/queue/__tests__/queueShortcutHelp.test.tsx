import { render, screen } from "@testing-library/react";
import axe from "axe-core";
import { QueueShortcutHelp } from "../QueueShortcutHelp";
import { DENSE_KEY_MAP } from "../queueKeyMap";

describe("QueueShortcutHelp", () => {
  it("lists every row of the dense key map", () => {
    render(<QueueShortcutHelp />);
    for (const row of DENSE_KEY_MAP) expect(screen.getByText(row.description)).toBeInTheDocument();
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

import { fireEvent, render, screen } from "@testing-library/react";
import axe from "axe-core";
import { getSingleCharEnabled, setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { KeyboardShortcutsTab } from "../KeyboardShortcutsTab";

beforeEach(() => localStorage.clear());

const toggle = () => screen.getByRole("switch", { name: "Enable single-character shortcuts" });

describe("KeyboardShortcutsTab single-character shortcuts switch", () => {
  it("is on by default, and its checked state follows and persists each click", () => {
    render(<KeyboardShortcutsTab />);
    expect(toggle()).toBeChecked();
    fireEvent.click(toggle());
    expect(toggle()).not.toBeChecked();
    expect(getSingleCharEnabled()).toBe(false);
    fireEvent.click(toggle());
    expect(toggle()).toBeChecked();
    expect(getSingleCharEnabled()).toBe(true);
  });

  it("loads a stored off setting and has no axe violations", async () => {
    setSingleCharEnabled(false);
    const { container } = render(<KeyboardShortcutsTab />);
    expect(toggle()).not.toBeChecked();
    const results = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(results.violations).toEqual([]);
  });
});

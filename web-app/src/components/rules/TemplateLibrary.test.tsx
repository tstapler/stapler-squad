import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { TemplateLibrary } from "./TemplateLibrary";
import { RULE_TEMPLATES } from "@/lib/ruleTemplates";

describe("TemplateLibrary", () => {
  it("renders nothing when closed", () => {
    render(<TemplateLibrary open={false} onClose={jest.fn()} onSelect={jest.fn()} />);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("opens as a named dialog with initial focus inside it", () => {
    render(<TemplateLibrary open onClose={jest.fn()} onSelect={jest.fn()} />);
    const dialog = screen.getByRole("dialog", { name: "Start from a template" });
    expect(dialog).toHaveAccessibleDescription(/Select a starting point/);
    expect(dialog).toContainElement(document.activeElement as HTMLElement);
  });

  it("selecting a template reports it and closes", () => {
    const onSelect = jest.fn();
    const onClose = jest.fn();
    render(<TemplateLibrary open onClose={onClose} onSelect={onSelect} />);
    fireEvent.click(screen.getByRole("button", { name: new RegExp(RULE_TEMPLATES[0].title) }));
    expect(onSelect).toHaveBeenCalledWith(RULE_TEMPLATES[0]);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("closes on Escape, on a backdrop press, and from the start-from-scratch link", async () => {
    const onClose = jest.fn();
    render(<TemplateLibrary open onClose={onClose} onSelect={jest.fn()} />);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole("button", { name: "Start from scratch instead" }));
    expect(onClose).toHaveBeenCalledTimes(3);
  });

  it("restores focus to the opener when it closes", async () => {
    function Harness() {
      const [open, setOpen] = React.useState(false);
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>{/* analytics-exempt */}open</button>
          <TemplateLibrary open={open} onClose={() => setOpen(false)} onSelect={jest.fn()} />
        </>
      );
    }
    render(<Harness />);
    const opener = screen.getByText("open");
    opener.focus();
    fireEvent.click(opener);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(opener).toHaveFocus());
  });
});

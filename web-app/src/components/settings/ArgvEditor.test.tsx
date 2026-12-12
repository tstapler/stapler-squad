import React, { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ArgvEditor } from "./ArgvEditor";
import { CommandPreview } from "./CommandPreview";

beforeAll(() => {
  jest.spyOn(console, "error").mockImplementation(() => {});
});

function Harness({ initial = [""] }: { initial?: string[] }) {
  const [argv, setArgv] = useState(initial);
  return (
    <>
      <ArgvEditor value={argv} onChange={setArgv} />
      <CommandPreview argv={argv.filter((a) => a !== "")} />
    </>
  );
}

describe("ArgvEditor", () => {
  it("splits a pasted command line into one row per argument and previews each delimited", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    await user.click(screen.getByTestId("argv-paste-toggle"));
    await user.click(screen.getByTestId("argv-paste-input"));
    await user.paste("<wrapper> ssh --stdio {target}");
    await user.click(screen.getByTestId("argv-paste-apply"));

    expect(screen.getAllByRole("textbox", { name: /^Argument \d$/ })).toHaveLength(4);
    expect(screen.getByTestId("argv-input-2")).toHaveValue("--stdio");
    expect(screen.getByTestId("command-preview-arg-0")).toHaveTextContent('"<wrapper>"');
    expect(screen.getByTestId("command-preview-arg-3")).toHaveTextContent('"{target}"');
    expect(screen.queryByTestId("argv-paste-input")).not.toBeInTheDocument();
  });

  it("marks an element containing whitespace aria-invalid and offers a Split button", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a b", "c"]} />);

    const field = screen.getByTestId("argv-input-0");
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(field).toHaveAccessibleDescription(/contains a space/);
    expect(screen.getByTestId("argv-input-1")).not.toHaveAttribute("aria-invalid");

    await user.click(screen.getByTestId("argv-split-0"));

    expect(screen.getByTestId("argv-input-0")).toHaveValue("a");
    expect(screen.getByTestId("argv-input-1")).toHaveValue("b");
    expect(screen.getByTestId("argv-input-2")).toHaveValue("c");
    expect(screen.getByTestId("argv-input-0")).not.toHaveAttribute("aria-invalid");
  });

  it("adds and removes rows", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["x"]} />);

    await user.click(screen.getByTestId("argv-add"));
    expect(screen.getByTestId("argv-input-1")).toBeInTheDocument();
    await user.click(screen.getByTestId("argv-remove-0"));
    expect(screen.queryByTestId("argv-input-1")).not.toBeInTheDocument();
    expect(screen.getByTestId("argv-input-0")).toHaveValue("");
  });

  it("gives each Split button a name unique to its row", () => {
    render(<Harness initial={["a b", "c d"]} />);

    expect(screen.getByRole("button", { name: "Split argument 1" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Split argument 2" })).toBeInTheDocument();
  });

  it("reports a row error politely (role=status), not as an assertive alert that interrupts typing", () => {
    render(<Harness initial={["a b"]} />);

    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByTestId("argv-error-0")).toHaveAttribute("role", "status");
    expect(screen.getByRole("textbox", { name: "Argument 1" })).toHaveAccessibleDescription(/contains a space/);
  });

  it("announces the remaining count in a persistent polite region after Remove", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a", "b", "c", "d"]} />);
    const live = screen.getByTestId("argv-live");
    expect(live).toHaveAttribute("aria-live", "polite");
    expect(live).toBeEmptyDOMElement();

    await user.click(screen.getByRole("button", { name: "Remove argument 3" }));

    expect(live).toHaveTextContent("Removed argument 3. 3 remain.");
  });

  it("clears a stale announcement on the next edit so an identical one is announced again", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a b", "c"]} />);
    const live = screen.getByTestId("argv-live");

    await user.click(screen.getByTestId("argv-split-0"));
    expect(live).toHaveTextContent("Split into 2 arguments.");
    await user.type(screen.getByTestId("argv-input-0"), " x");

    expect(live).toBeEmptyDOMElement();
  });

  it("announces the split and focuses the first new row after Split", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a", "b c d"]} />);

    await user.click(screen.getByRole("button", { name: "Split argument 2" }));

    expect(screen.getByTestId("argv-live")).toHaveTextContent("Split into 3 arguments.");
    expect(screen.getByRole("textbox", { name: "Argument 2" })).toHaveFocus();
  });

  it("focuses the next row when row 1 is removed (there is no previous row)", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a", "b"]} />);

    await user.click(screen.getByRole("button", { name: "Remove argument 1" }));

    expect(screen.getByRole("textbox", { name: "Argument 1" })).toHaveValue("b");
    expect(screen.getByRole("textbox", { name: "Argument 1" })).toHaveFocus();
  });

  it("moves focus to the new row after Add", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["x"]} />);

    await user.click(screen.getByRole("button", { name: "Add argument" }));

    expect(screen.getByRole("textbox", { name: "Argument 2" })).toHaveFocus();
  });

  it("moves focus to the previous row after Remove, or to Add when none is left", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a", "b"]} />);

    await user.click(screen.getByRole("button", { name: "Remove argument 2" }));
    expect(screen.getByRole("textbox", { name: "Argument 1" })).toHaveFocus();

    await user.click(screen.getByRole("button", { name: "Remove argument 1" }));
    expect(screen.getByRole("button", { name: "Add argument" })).toHaveFocus();
  });

  it("keeps the DOM node of a surviving row when an earlier row is removed", async () => {
    const user = userEvent.setup();
    render(<Harness initial={["a", "b"]} />);
    const second = screen.getByRole("textbox", { name: "Argument 2" });

    await user.click(screen.getByRole("button", { name: "Remove argument 1" }));

    expect(screen.getByRole("textbox", { name: "Argument 1" })).toBe(second);
  });
});

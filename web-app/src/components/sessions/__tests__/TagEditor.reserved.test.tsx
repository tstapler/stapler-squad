/**
 * Tags the server sets on the sessions it runs cannot be added or removed here; the
 * editor says so instead of sending a request the server refuses.
 */

import { render, screen, fireEvent } from "@testing-library/react";
import { TagEditor } from "../TagEditor";

describe("TagEditor — server-set tags", () => {
  it("TagEditor_should_NotOfferRemoval_When_TagIsServerSet", () => {
    const onSave = jest.fn();
    render(
      <TagEditor tags={["backlog:work", "mine"]} tagProvenance={{}} onSave={onSave} onCancel={jest.fn()} sessionTitle="S" />
    );

    expect(screen.queryByRole("button", { name: "Remove tag backlog:work" })).toBeNull();
    expect(screen.getByRole("button", { name: "Remove tag mine" })).not.toBeNull();
    expect(screen.getByText("Set by the server")).not.toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Remove tag mine" }));
    fireEvent.click(screen.getByRole("button", { name: "Save Tags" }));
    expect(onSave).toHaveBeenCalledWith(["backlog:work"]);
  });

  it("TagEditor_should_ExplainTheRefusal_When_AddingAServerSetTag", () => {
    const onSave = jest.fn();
    render(<TagEditor tags={[]} tagProvenance={{}} onSave={onSave} onCancel={jest.fn()} sessionTitle="S" />);

    fireEvent.change(screen.getByPlaceholderText("Add a new tag..."), { target: { value: "backlog:triage" } });
    fireEvent.click(screen.getByRole("button", { name: "Add" }));

    expect(screen.getByText("That tag is set by the server and cannot be added here")).not.toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Save Tags" }));
    expect(onSave).toHaveBeenCalledWith([]);
  });
});

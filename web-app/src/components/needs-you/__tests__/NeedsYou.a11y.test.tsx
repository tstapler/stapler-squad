import { fireEvent, render, screen } from "@testing-library/react";
import axe from "axe-core";
import { NeedsYouCards } from "../NeedsYouCards";
import { NeedsYouSplit } from "../NeedsYouSplit";
import { allRows } from "../fixtures";

const actions = {
  submitAsk: jest.fn().mockResolvedValue({ applied: true, results: [] }),
  answerLegacy: jest.fn().mockResolvedValue({ applied: true }),
};

// jsdom has no layout, so contrast is left to the Playwright axe run on the page.
const violations = async (node: Element) =>
  (await axe.run(node, { rules: { "color-contrast": { enabled: false }, region: { enabled: false } } })).violations.map(
    (v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`,
  );

beforeEach(() => window.localStorage.clear());

describe.each([
  ["cards", NeedsYouCards],
  ["split", NeedsYouSplit],
] as const)("Needs you accessibility, %s layout", (_name, Layout) => {
  it.each(allRows.map((row) => [row.id, row] as const))("has no axe violations for %s", async (_id, row) => {
    const { container } = render(<Layout requests={[row]} actions={actions} onAnswerMirrored={jest.fn()} />);
    expect(screen.queryByTestId("needs-you-empty")).toBeNull();
    expect(await violations(container)).toEqual([]);
  });

  it("has no axe violations with every entry listed and a choice made", async () => {
    const { container } = render(<Layout requests={allRows} actions={actions} onAnswerMirrored={jest.fn()} />);
    fireEvent.click(screen.getAllByRole("button", { pressed: false })[0]);
    expect(await violations(container)).toEqual([]);
  });
});

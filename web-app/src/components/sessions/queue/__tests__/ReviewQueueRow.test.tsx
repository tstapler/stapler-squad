import { fireEvent, render, screen } from "@testing-library/react";
import axe from "axe-core";
import { ReviewQueueRow } from "../ReviewQueueRow";
import type { RovingRowProps } from "../useRovingRows";
import { NOW_MS, makeApprovalItem, makeReviewItem } from "./queueFixtures";

const roving: RovingRowProps = {
  ref: () => {}, tabIndex: 0, onKeyDown: () => {}, onFocus: () => {}, "aria-keyshortcuts": "ArrowDown ArrowUp j k",
};

function renderRow(props: Partial<React.ComponentProps<typeof ReviewQueueRow>> = {}) {
  const onOpen = jest.fn();
  const utils = render(
    <div role="list">
      <ReviewQueueRow item={makeApprovalItem("sess-9", { risk_level: "high" })} nowMs={NOW_MS} current={false} onOpen={onOpen} roving={roving} {...props} />
    </div>
  );
  return { onOpen, ...utils };
}

describe("ReviewQueueRow", () => {
  it("keeps the legacy testid contract and opens on click", () => {
    const { onOpen } = renderRow();
    expect(screen.getByTestId("review-item")).toHaveAttribute("data-session-id", "sess-9");
    fireEvent.click(screen.getByTestId("review-item-sess-9"));
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it("marks the current row with the current-item wrapper and aria-current", () => {
    renderRow({ current: true });
    expect(screen.getByTestId("current-item")).toBeInTheDocument();
    expect(screen.getByTestId("review-item-sess-9")).toHaveAttribute("aria-current", "true");
  });

  it("shows severity text, the command, and the waiting age once", () => {
    renderRow();
    expect(screen.getByTestId("row-severity-sess-9")).toHaveTextContent("High");
    expect(screen.getByRole("button")).toHaveTextContent("rm -rf build/");
    expect(screen.getByText("Waiting 7m")).toBeInTheDocument();
  });

  it("renders actions outside the row button, only on the current row", () => {
    const actions = <button data-testid="approve-sess-9">Approve</button>;
    const { rerender } = renderRow({ actions });
    expect(screen.queryByTestId("approve-sess-9")).toBeNull();
    rerender(
      <div role="list">
        <ReviewQueueRow item={makeApprovalItem("sess-9")} nowMs={NOW_MS} current onOpen={jest.fn()} roving={roving} actions={actions} />
      </div>
    );
    const approve = screen.getByTestId("approve-sess-9");
    expect(screen.getByTestId("review-item-sess-9")).not.toContainElement(approve);
  });

  it("clears the focus tracker only for its own id", () => {
    const focusedIdRef = { current: null as string | null };
    renderRow({ focusedIdRef });
    fireEvent.focus(screen.getByTestId("review-item-sess-9"));
    expect(focusedIdRef.current).toBe("sess-9");
    focusedIdRef.current = "other";
    fireEvent.blur(screen.getByTestId("review-item-sess-9"));
    expect(focusedIdRef.current).toBe("other");
  });

  it("dims and names the rule while auto-resolved", () => {
    renderRow({ autoResolvedRule: "allow-ls" });
    expect(screen.getByRole("button")).toHaveTextContent("Auto-resolved by rule: allow-ls");
    expect(screen.getByTestId("review-item")).toHaveAttribute("data-auto-resolved", "true");
  });

  it("has no axe violations inside a list (no nested-interactive)", async () => {
    const { container } = renderRow({ item: makeReviewItem({ sessionName: "Idle session" }) });
    const results = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(results.violations.map((v) => v.id)).toEqual([]);
  });
});

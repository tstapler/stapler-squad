/** DiffViewer is only mounted while the diff tab is shown, so mounting it is what triggers the diff fetch. */
import { render, screen, act, within } from "@testing-library/react";

const ensureDiff = jest.fn();
let mockDiff: { content: string; added: number; removed: number; contextLines?: number } | null = null;
jest.mock("@/lib/contexts/SessionVcsContext", () => ({
  useSessionVcsContext: () => ({
    diff: mockDiff,
    diffLoading: mockDiff === null,
    refreshDiff: jest.fn(),
    ensureDiff,
    diffContextLines: 13, // what is currently requested, which the content may lag behind
    setDiffContextLines: jest.fn(),
  }),
}));
jest.mock("./CIStatusBadge", () => ({ CIStatusBadge: () => null }));

import { DiffViewer } from "./DiffViewer";

const manyFiles = (n: number) =>
  Array.from({ length: n }, (_, i) =>
    [`diff --git a/f${i}.ts b/f${i}.ts`, `--- a/f${i}.ts`, `+++ b/f${i}.ts`, "@@ -1,1 +1,1 @@", "-a", "+b"].join("\n"),
  ).join("\n") + "\n";

describe("DiffViewer lazy diff", () => {
  beforeEach(() => {
    ensureDiff.mockClear();
    mockDiff = null;
  });

  it("DiffViewer_should_RequestDiffOnce_When_Mounted", () => {
    const { rerender } = render(<DiffViewer />);
    rerender(<DiffViewer />);
    expect(ensureDiff).toHaveBeenCalledTimes(1);
  });

  it("DiffViewer_should_NotRequestDiff_When_NotMounted", () => {
    expect(ensureDiff).not.toHaveBeenCalled();
  });

  /** A 10-line file with line 3 changed, shown with `last` as its final line. */
  const shortFile = (last: number) =>
    [
      "diff --git a/s.txt b/s.txt", "--- a/s.txt", "+++ b/s.txt", `@@ -1,${last} +1,${last} @@`, " 1", " 2", "-3", "+three",
      ...Array.from({ length: last - 3 }, (_, i) => ` ${i + 4}`), "",
    ].join("\n");

  it.each([
    ["the expanded content has arrived", shortFile(10), 13, 0],
    ["the old content is still shown", shortFile(6), 0, 1],
  ])("DiffViewer_should_judgeMoreBelowByTheContentsOwnContext_When %s", (_name, content, contextLines, buttons) => {
    mockDiff = { content, added: 1, removed: 1, contextLines };
    render(<DiffViewer />);
    expect(screen.queryAllByTestId("diff-expand-below")).toHaveLength(buttons);
  });

  it("DiffViewer_should_renderFileBodiesOnlyWhenScrolledNearView", () => {
    const observed: { el: Element; cb: (e: { isIntersecting: boolean }[]) => void }[] = [];
    (globalThis as { IntersectionObserver?: unknown }).IntersectionObserver = class {
      constructor(private cb: (e: { isIntersecting: boolean }[]) => void) {}
      observe(el: Element) {
        observed.push({ el, cb: this.cb });
      }
      disconnect() {}
    };
    try {
      mockDiff = { content: manyFiles(17), added: 17, removed: 17 };
      render(<DiffViewer />);
      expect(screen.getAllByTestId("diff-file")).toHaveLength(17);
      expect(screen.queryAllByTestId("diff-line")).toHaveLength(0); // nothing rendered yet
      expect(screen.getAllByTestId("diff-file-pending")).toHaveLength(17);

      act(() => observed[3].cb([{ isIntersecting: true }]));
      const fourth = screen.getAllByTestId("diff-file")[3];
      expect(within(fourth).getAllByTestId("diff-line")).toHaveLength(2);
      expect(screen.getAllByTestId("diff-line")).toHaveLength(2); // the other 16 stay unrendered
    } finally {
      delete (globalThis as { IntersectionObserver?: unknown }).IntersectionObserver;
    }
  });
});

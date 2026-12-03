/** DiffViewer is only mounted while the diff tab is shown, so mounting it is what triggers the diff fetch. */
import { render, screen, act, within } from "@testing-library/react";

const ensureDiff = jest.fn();
let mockDiff: { content: string; added: number; removed: number } | null = null;
jest.mock("@/lib/contexts/SessionVcsContext", () => ({
  useSessionVcsContext: () => ({ diff: mockDiff, diffLoading: mockDiff === null, refreshDiff: jest.fn(), ensureDiff }),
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

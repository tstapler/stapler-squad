import { render, screen, fireEvent, within } from "@testing-library/react";
import { DiffPane } from "../../DiffPane";

jest.mock("@/components/sessions/files/engine/LezerHighlighter", () => ({
  LezerHighlighter: class {
    tokenize() {
      return Promise.resolve([]);
    }
  },
}));

const file = (name: string, body: string[], header: string[] = []) =>
  [`diff --git a/${name} b/${name}`, ...header, `--- a/${name}`, `+++ b/${name}`, ...body];

const DIFF = [
  ...file("src/lib/a.ts", ["@@ -1,3 +1,3 @@", " keep", "-let a = 1;", "+let a = 2;", " end", "@@ -30,2 +30,2 @@", " tail", "-x", "+y"]),
  ...file("src/lib/b.ts", ["@@ -1,1 +1,1 @@", "-old", "+new"]),
  ...file("docs/readme.md", ["@@ -0,0 +1,1 @@", "+hi"], ["new file mode 100644"]),
  "diff --git a/logo.png b/logo.png",
  "Binary files a/logo.png and b/logo.png differ",
  "",
].join("\n");

const renderPane = (props: Partial<React.ComponentProps<typeof DiffPane>> = {}) =>
  render(<DiffPane content={DIFF} added={5} removed={3} sessionKey="s1" {...props} />);

beforeEach(() => localStorage.clear());

describe("RichDiff", () => {
  it("RichDiff_should_showOneLineNumberPerLogicalLine_When_Wrapped", () => {
    renderPane();
    const a = screen.getAllByTestId("diff-file")[0];
    const rows = within(a).getAllByTestId("diff-line");
    expect(rows).toHaveLength(7); // 4 + 3 logical lines, regardless of wrapping
    rows.forEach((r) => expect(r.children).toHaveLength(4)); // old#, new#, marker, code — never a second number cell
  });

  it("RichDiff_should_persistWrapPreference_When_Toggled", () => {
    const { unmount } = renderPane();
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "true");
    fireEvent.click(screen.getByTestId("diff-settings"));
    fireEvent.click(screen.getByTestId("diff-setting-wrap"));
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "false");
    unmount();
    renderPane();
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "false");
  });

  it("RichDiff_should_hideSidebar_When_ToggledAndRememberIt", () => {
    const { unmount } = renderPane();
    expect(screen.getByTestId("diff-sidebar")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("diff-sidebar-toggle"));
    expect(screen.queryByTestId("diff-sidebar")).toBeNull();
    unmount();
    renderPane();
    expect(screen.queryByTestId("diff-sidebar")).toBeNull();
  });

  it("RichDiff_should_resizeSidebarWithKeyboardAndPersistWidth", () => {
    renderPane();
    const sep = screen.getByTestId("diff-sidebar-resizer");
    fireEvent.keyDown(sep, { key: "ArrowRight" });
    expect(screen.getByTestId("diff-sidebar")).toHaveStyle({ width: "276px" });
    expect(JSON.parse(localStorage.getItem("ssq.diff.sidebarWidth") ?? "0")).toBe(276);
  });

  it("RichDiff_should_groupTreeByDirectoryAndFilter", () => {
    renderPane();
    expect(screen.getAllByTestId("diff-tree-dir").map((d) => d.textContent)).toEqual(
      expect.arrayContaining([expect.stringContaining("src/lib"), expect.stringContaining("docs")]),
    );
    fireEvent.change(screen.getByTestId("diff-sidebar-filter"), { target: { value: "readme" } });
    expect(screen.getAllByTestId("diff-tree-file")).toHaveLength(1);
  });

  it("RichDiff_should_trackViewedProgressPerSession_And_FoldTheFile", () => {
    const { unmount } = renderPane();
    expect(screen.getByTestId("diff-viewed-progress")).toHaveTextContent("0 / 4 files viewed");
    fireEvent.click(screen.getAllByTestId("diff-file-viewed")[0]);
    expect(screen.getByTestId("diff-viewed-progress")).toHaveTextContent("1 / 4 files viewed");
    expect(within(screen.getAllByTestId("diff-file")[0]).queryAllByTestId("diff-line")).toHaveLength(0);
    unmount();
    const second = renderPane();
    expect(screen.getByTestId("diff-viewed-progress")).toHaveTextContent("1 / 4 files viewed");
    second.unmount();
    renderPane({ sessionKey: "other" });
    expect(screen.getByTestId("diff-viewed-progress")).toHaveTextContent("0 / 4 files viewed");
  });

  it("RichDiff_should_showPlaceholder_When_FileIsBinary", () => {
    renderPane();
    const bin = screen.getAllByTestId("diff-file")[3];
    expect(within(bin).getByTestId("diff-file-placeholder")).toHaveTextContent("Binary file not shown");
  });

  it("RichDiff_should_showStatusMarkers", () => {
    renderPane();
    expect(screen.getAllByTestId("diff-status-added").length).toBeGreaterThan(0);
    expect(screen.getAllByTestId("diff-status-modified").length).toBeGreaterThan(0);
  });

  it("RichDiff_should_highlightChangedWords_InBothModes", () => {
    renderPane();
    const unified = within(screen.getAllByTestId("diff-file")[0]).getAllByTestId("diff-line")[1];
    expect(unified.textContent).toContain("let a = 1;");
    fireEvent.click(screen.getByTestId("diff-mode-split"));
    const split = within(screen.getAllByTestId("diff-file")[0]).getAllByTestId("diff-line")[1];
    expect(split.children).toHaveLength(4); // left code, old#, new#, right code
  });

  it("RichDiff_should_reportDifferenceCount_And_RevealCollapsedFile_When_NextPressed", () => {
    renderPane();
    expect(screen.getByTestId("diff-difference-count")).toHaveTextContent("4 differences");
    fireEvent.click(screen.getAllByTestId("diff-file-toggle")[1]); // collapse b.ts
    expect(within(screen.getAllByTestId("diff-file")[1]).queryAllByTestId("diff-line")).toHaveLength(0);
    fireEvent.click(screen.getByTestId("diff-next-hunk"));
    fireEvent.click(screen.getByTestId("diff-next-hunk"));
    fireEvent.click(screen.getByTestId("diff-next-hunk")); // lands on b.ts hunk
    expect(screen.getByTestId("diff-hunk-counter")).toHaveTextContent("3/4");
    expect(within(screen.getAllByTestId("diff-file")[1]).getAllByTestId("diff-line").length).toBeGreaterThan(0);
  });

  it("RichDiff_should_offerExpandHiddenLines_BetweenHunks", () => {
    const onChange = jest.fn();
    renderPane({ onContextLinesChange: onChange, contextLines: 0 });
    fireEvent.click(screen.getByTestId("diff-expand-hidden"));
    expect(onChange).toHaveBeenCalledWith(-1);
    expect(screen.getByTestId("diff-expand-hidden")).toHaveTextContent("Expand 26 hidden lines");
  });
});

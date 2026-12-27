import { render, screen, fireEvent, within, waitFor } from "@testing-library/react";
import { DiffPane } from "../../DiffPane";
import { FUNCS_IN_A, FUNCS_IN_B } from "@/lib/diff/__tests__/serverDiffs";

jest.mock("@/components/sessions/files/engine/LezerHighlighter", () => ({
  LezerHighlighter: class {
    tokenize() {
      return Promise.resolve([{ from: 0, to: 1, className: "ssq-tok-keyword" }]);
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

  it("RichDiff_should_returnFocusToTrigger_When_SettingsMenuClosedWithEscape", () => {
    renderPane();
    fireEvent.click(screen.getByTestId("diff-settings"));
    expect(screen.getByTestId("diff-setting-wrap")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("diff-setting-wrap"), { key: "ArrowDown" });
    expect(screen.getByTestId("diff-setting-ignore-whitespace")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("diff-setting-ignore-whitespace"), { key: "Escape" });
    expect(screen.queryByTestId("diff-settings-menu")).toBeNull();
    expect(screen.getByTestId("diff-settings")).toHaveFocus();
  });

  it("RichDiff_should_showStatusMarkers", () => {
    renderPane();
    const files = screen.getAllByTestId("diff-file");
    expect(within(files[0]).getByTestId("diff-status-modified")).toBeInTheDocument();
    expect(within(files[2]).getByTestId("diff-status-added")).toBeInTheDocument();
  });

  it("RichDiff_should_highlightChangedWords_InBothModes", () => {
    renderPane();
    const unified = within(screen.getAllByTestId("diff-file")[0]).getAllByTestId("diff-line")[1];
    expect(unified.textContent).toContain("let a = 1;");
    expect(unified.querySelector('[data-intraline="true"]')).toHaveTextContent("1");
    fireEvent.click(screen.getByTestId("diff-mode-split"));
    const split = within(screen.getAllByTestId("diff-file")[0]).getAllByTestId("diff-line")[1];
    expect(split.children).toHaveLength(4); // left code, old#, new#, right code
    expect(split.querySelectorAll('[data-intraline="true"]')).toHaveLength(2); // one changed word per side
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
    // The server only expands the whole diff, and the label has to say so.
    expect(screen.getByTestId("diff-expand-hidden")).toHaveTextContent("Expand all files in full (26 hidden lines here)");
  });

  it("RichDiff_should_requestTenMoreLines_When_AGapStepIsClicked", () => {
    const onChange = jest.fn();
    renderPane({ onContextLinesChange: onChange, contextLines: 0 });
    fireEvent.click(screen.getAllByTestId("diff-expand-above")[0]);
    expect(onChange).toHaveBeenCalledWith(13);
    expect(screen.getAllByTestId("diff-expand-above")[0]).toHaveAccessibleName("Show 10 more lines above (all changes)");
  });

  it("RichDiff_should_openAndMarkTheFile_When_PickedInTheSidebar", () => {
    renderPane();
    fireEvent.click(screen.getAllByTestId("diff-file-toggle")[1]);
    const entry = within(screen.getByTestId("diff-sidebar")).getByTitle("src/lib/b.ts");
    fireEvent.click(entry);
    expect(entry).toHaveAttribute("aria-current", "true");
    expect(within(screen.getAllByTestId("diff-file")[1]).getAllByTestId("diff-line")).toHaveLength(2);
  });

  const bigFile = (changed: number, context: number) =>
    [
      ...file("big.ts", [
        `@@ -1,${context} +1,${context + changed} @@`,
        ...Array.from({ length: context }, (_, i) => ` c${i}`),
        ...Array.from({ length: changed }, (_, i) => `+n${i}`),
      ]),
      "",
    ].join("\n");

  it("RichDiff_should_deferALargeFile_UntilAsked", () => {
    render(<DiffPane content={bigFile(3001, 0)} added={3001} removed={0} />);
    expect(screen.queryAllByTestId("diff-line")).toHaveLength(0);
    fireEvent.click(screen.getByTestId("diff-show-large"));
    expect(screen.getAllByTestId("diff-line")).toHaveLength(3001);
  });

  it("RichDiff_should_deferAFile_When_ContextLinesMakeItLarge", () => {
    render(<DiffPane content={bigFile(1, 3000)} added={1} removed={0} />);
    expect(screen.getByTestId("diff-file-placeholder")).toHaveTextContent("Large diff (3001 lines) not rendered");
  });

  it("RichDiff_should_renderALargeFile_When_NextLandsInIt", () => {
    const content = [...file("small.ts", ["@@ -1 +1 @@", "-a", "+b"]), bigFile(3001, 0)].join("\n");
    render(<DiffPane content={content} added={3002} removed={1} />);
    fireEvent.click(screen.getByTestId("diff-next-hunk"));
    fireEvent.click(screen.getByTestId("diff-next-hunk"));
    expect(screen.queryByTestId("diff-show-large")).toBeNull();
    expect(screen.getAllByTestId("diff-line").length).toBeGreaterThan(3000);
    fireEvent.click(screen.getByTestId("diff-prev-hunk")); // stays rendered once reached
    expect(screen.queryByTestId("diff-show-large")).toBeNull();
  });

  it("RichDiff_should_keepTheFileOpen_When_ContextAskedFromItMakesItLarge", () => {
    const view = (content: string, contextLines: number) => (
      <DiffPane content={content} added={1} removed={0} contextLines={contextLines} onContextLinesChange={() => {}} />
    );
    const gap = [...file("big.ts", ["@@ -40,1 +40,2 @@", " c", "+n"]), ""].join("\n");
    const { rerender } = render(view(gap, 0));
    fireEvent.click(screen.getByTestId("diff-expand-above"));
    rerender(view(bigFile(1, 3100), 13));
    expect(screen.queryByTestId("diff-show-large")).toBeNull();
    expect(screen.getAllByTestId("diff-line")).toHaveLength(3101);
  });

  const tail = (header: string[], hunk: string[]) => [...file("t.ts", hunk, header), ""].join("\n");

  it.each([
    ["an added file", ["new file mode 100644"], ["@@ -0,0 +1,2 @@", "+a", "+b"], 0],
    ["a change that reaches the end of the file", [], ["@@ -1,5 +1,5 @@", " a", " b", " c", "-d", "+D", " e"], 0],
    ["a change with a full context below", [], ["@@ -1,5 +1,5 @@", " a", "-b", "+B", " c", " d", " e"], 1],
  ])("RichDiff_should_offerMoreBelowOnlyWhenThereCanBeMore_For %s", (_name, header, hunk, buttons) => {
    render(<DiffPane content={tail(header, hunk)} added={1} removed={1} onContextLinesChange={() => {}} />);
    expect(screen.queryAllByTestId("diff-expand-below")).toHaveLength(buttons);
  });

  it("RichDiff_should_keepFocusAndShortcuts_When_ShowDiffIsClicked", () => {
    render(<DiffPane content={bigFile(3001, 0)} added={3001} removed={0} />);
    const show = screen.getByTestId("diff-show-large");
    show.focus();
    fireEvent.click(show);
    expect(screen.getByTestId("diff-file-toggle")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("diff-file-toggle"), { key: "w" });
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "false");
  });

  const one = (line: string, index: string) =>
    [...file("a.ts", ["@@ -1 +1 @@", "-old", `+${line}`], [`index ${index} 100644`]), ""].join("\n");

  it("RichDiff_should_dropViewed_When_TheFileContentChanges", () => {
    const view = (content: string) => <DiffPane content={content} added={1} removed={0} sessionKey="s1" />;
    const moreContext = FUNCS_IN_A.replace("@@ -1,4 +1,5 @@", "@@ -1,5 +1,6 @@") + " }\n";
    const first = render(view(FUNCS_IN_A));
    fireEvent.click(screen.getByTestId("diff-file-viewed"));
    first.rerender(view(moreContext));
    expect(screen.getByTestId("diff-file-viewed")).toBeChecked(); // more context is the same content
    first.unmount();
    const second = render(view(FUNCS_IN_A));
    expect(screen.getByTestId("diff-file-viewed")).toBeChecked();
    expect(screen.queryAllByTestId("diff-line")).toHaveLength(0); // a viewed file starts folded
    second.rerender(view(FUNCS_IN_B));
    expect(screen.getByTestId("diff-file-viewed")).not.toBeChecked();
    expect(screen.getAllByTestId("diff-line").length).toBeGreaterThan(0);
    second.rerender(<DiffPane content={DIFF} added={5} removed={3} sessionKey="s1" />); // file leaves
    second.rerender(view(FUNCS_IN_B)); // and returns changed
    expect(screen.getByTestId("diff-file-viewed")).not.toBeChecked();
  });

  it("RichDiff_should_keepEachSessionsStateApart_When_SessionKeyChangesWhileMounted", () => {
    const view = (content: string, key: string) => <DiffPane content={content} added={1} removed={1} sessionKey={key} />;
    const mine = render(view(one("two", "5..6"), "s2"));
    fireEvent.click(screen.getByTestId("diff-file-viewed"));
    mine.unmount();

    const { rerender } = render(view(DIFF, "s1"));
    fireEvent.click(screen.getAllByTestId("diff-file-toggle")[0]);
    fireEvent.change(screen.getByTestId("diff-sidebar-filter"), { target: { value: "readme" } });
    rerender(view(DIFF, "s2")); // the old session's diff is still on screen for a render
    expect(screen.getByTestId("diff-sidebar-filter")).toHaveValue("");
    expect(within(screen.getAllByTestId("diff-file")[0]).getAllByTestId("diff-line").length).toBeGreaterThan(0);
    rerender(view(one("two", "5..6"), "s2"));
    expect(screen.getByTestId("diff-file-viewed")).toBeChecked();
  });

  it("RichDiff_should_toggleWrap_When_WIsPressed", () => {
    renderPane({ autoFocus: true });
    fireEvent.keyDown(screen.getByTestId("diff-pane"), { key: "w" });
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "false");
  });

  it("RichDiff_should_keepShortcutsAlive_When_ViewedWasJustTicked", () => {
    renderPane();
    const box = screen.getAllByTestId("diff-file-viewed")[0];
    box.focus();
    fireEvent.click(box);
    fireEvent.keyDown(box, { key: "w" });
    expect(screen.getByTestId("diff-pane").querySelector("[data-wrap]")).toHaveAttribute("data-wrap", "false");
  });

  it("RichDiff_should_nameEachViewedCheckboxAfterItsFile", () => {
    renderPane();
    expect(screen.getByRole("checkbox", { name: "Viewed src/lib/b.ts" })).toBeInTheDocument();
  });

  it("RichDiff_should_keepChangeMarkers_InSplitView", () => {
    renderPane();
    fireEvent.click(screen.getByTestId("diff-mode-split"));
    const row = within(screen.getAllByTestId("diff-file")[1]).getAllByTestId("diff-line")[0];
    expect(row.querySelector('[data-side="left"]')).toHaveTextContent("-old");
    expect(row.querySelector('[data-side="right"]')).toHaveTextContent("+new");
  });

  it("RichDiff_should_hideWhitespaceOnlyChanges_When_IgnoreWhitespaceIsOn", () => {
    const content = [...file("ws.ts", ["@@ -1 +1 @@", "-a = 1;", "+a  =  1;"]), ""].join("\n");
    render(<DiffPane content={content} added={1} removed={1} />);
    expect(document.querySelector('[data-intraline="true"]')).not.toBeNull();
    fireEvent.click(screen.getByTestId("diff-settings"));
    fireEvent.click(screen.getByTestId("diff-setting-ignore-whitespace"));
    expect(document.querySelector('[data-intraline="true"]')).toBeNull();
  });

  it("RichDiff_should_notCrash_When_AHunkGrowsUnderExistingTokens", async () => {
    const small = ["diff --git a/a.ts b/a.ts", "--- a/a.ts", "+++ b/a.ts", "@@ -1,2 +1,2 @@", "-a", "+b", ""].join("\n");
    const big = ["diff --git a/a.ts b/a.ts", "--- a/a.ts", "+++ b/a.ts", "@@ -1,6 +1,6 @@", " c1", " c2", " c3", "-a", "+b", " c4", ""].join("\n");
    const { rerender } = render(<DiffPane content={small} added={1} removed={1} />);
    await waitFor(() => expect(document.querySelector("[data-token]")).not.toBeNull()); // tokens for the 2-line hunk are in
    rerender(<DiffPane content={big} added={1} removed={1} />);
    expect(await screen.findAllByTestId("diff-line")).toHaveLength(6);
  });
});

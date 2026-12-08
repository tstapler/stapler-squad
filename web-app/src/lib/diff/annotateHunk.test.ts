import { parseDiff } from "@/lib/utils/parseDiff";
import { annotateHunk, hiddenLinesAbove, renderedLineCount } from "./annotateHunk";

const diff = (body: string[]) => parseDiff(["diff --git a/f.ts b/f.ts", "--- a/f.ts", "+++ b/f.ts", ...body, ""].join("\n"));

describe("annotateHunk", () => {
  it("annotateHunk_should_pairDeletesWithAddsAndMarkWords", () => {
    const [f] = diff(["@@ -1,3 +1,3 @@", " keep", "-let a = 1;", "+let a = 2;", " end"]);
    const ann = annotateHunk(f.changes[0], false);
    expect(ann[0].ranges).toEqual([]);
    expect(ann[1].ranges).toEqual([{ from: 8, to: 9 }]);
    expect(ann[2].ranges).toEqual([{ from: 8, to: 9 }]);
  });

  it("annotateHunk_should_leaveUnpairedLinesWithoutRanges", () => {
    const [f] = diff(["@@ -1,1 +1,2 @@", "-a", "+a", "+b"]);
    const ann = annotateHunk(f.changes[0], false);
    expect(ann[2]).toEqual({ ranges: [], whitespaceOnly: false });
  });

  it("annotateHunk_should_flagWhitespaceOnlyPairs_When_IgnoreWhitespaceOn", () => {
    const [f] = diff(["@@ -1,1 +1,1 @@", "-a = 1", "+    a  = 1"]);
    expect(annotateHunk(f.changes[0], true).map((a) => a.whitespaceOnly)).toEqual([true, true]);
    expect(annotateHunk(f.changes[0], false).map((a) => a.whitespaceOnly)).toEqual([false, false]);
  });
});

describe("hunk collapsing", () => {
  const [f] = diff(["@@ -3,2 +3,2 @@", " a", "-b", "+c", "@@ -30,2 +30,2 @@", " d", "-e", "+f"]);

  it("hiddenLinesAbove_should_countLinesBeforeFirstHunk", () => {
    expect(hiddenLinesAbove(f, 0)).toBe(2);
  });

  it("hiddenLinesAbove_should_countLinesBetweenHunks", () => {
    expect(hiddenLinesAbove(f, 1)).toBe(30 - (3 + 2));
  });

  it("hiddenLinesAbove_should_beZero_When_FileIsNew", () => {
    const [n] = diff(["@@ -0,0 +1,2 @@", "+x", "+y"]);
    expect(hiddenLinesAbove(n, 0)).toBe(0);
  });

  it("renderedLineCount_should_includeContextLines", () => {
    expect(renderedLineCount(f)).toBe(6);
  });
});

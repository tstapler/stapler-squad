import { intralineDiff, equalIgnoringWhitespace } from "./intraline";
import { segmentLine } from "./lineSegments";

describe("segmentLine cost", () => {
  it("segmentLine_should_readSpansLinearly_When_ThereAreThousands", () => {
    const n = 1000;
    let reads = 0;
    const spans = Array.from({ length: n }, (_, i) => ({
      get from() {
        reads++;
        return i * 2;
      },
      get to() {
        reads++;
        return i * 2 + 1;
      },
      className: "t",
    }));
    const out = segmentLine("x".repeat(n * 2), spans, []);
    expect(out.filter((s) => s.className === "t")).toHaveLength(n);
    expect(reads).toBeLessThan(n * 40); // a rescan per cut reads about n * n
  });

  it("segmentLine_should_markRangesAcrossManyCuts", () => {
    const out = segmentLine("abcdefgh", [{ from: 0, to: 2, className: "a" }, { from: 4, to: 8, className: "b" }], [{ from: 1, to: 3 }, { from: 6, to: 7 }]);
    expect(out.map((s) => [s.text, s.className, s.changed])).toEqual([
      ["a", "a", false], ["b", "a", true], ["c", undefined, true], ["d", undefined, false],
      ["ef", "b", false], ["g", "b", true], ["h", "b", false],
    ]);
  });

  it("segmentLine_should_skipHighlighting_When_TheLineIsHuge", () => {
    const text = "x".repeat(20_000);
    expect(segmentLine(text, [{ from: 0, to: 5, className: "a" }], [{ from: 1, to: 3 }])).toEqual([{ text, changed: false }]);
  });
});

describe("intralineDiff", () => {
  it("intralineDiff_should_keepSurrogatePairsWhole", () => {
    const r = intralineDiff("a 😀 b", "a 😁 b");
    expect(r.old).toEqual([{ from: 2, to: 4 }]);
    expect(r.new).toEqual([{ from: 2, to: 4 }]);
  });

  it("intralineDiff_should_markOnlyTheChangedWord", () => {
    const r = intralineDiff("foo(a, b)", "foo(a, c)");
    expect(r.old).toEqual([{ from: 7, to: 8 }]);
    expect(r.new).toEqual([{ from: 7, to: 8 }]);
  });

  it("intralineDiff_should_markInsertionsOnlyOnTheNewSide", () => {
    const r = intralineDiff("return x", "return x + 1");
    expect(r.old).toEqual([]);
    expect(r.new).toEqual([{ from: 8, to: 12 }]);
  });

  it("intralineDiff_should_markWholeLine_When_NothingInCommon", () => {
    const r = intralineDiff("abc", "xyz");
    expect(r.old).toEqual([{ from: 0, to: 3 }]);
    expect(r.new).toEqual([{ from: 0, to: 3 }]);
  });

  it("intralineDiff_should_markWholeLine_When_TooManyTokens", () => {
    const long = "a ".repeat(500);
    expect(intralineDiff(long, long + "b").new).toEqual([{ from: 0, to: long.length + 1 }]);
  });

  it("equalIgnoringWhitespace_should_ignoreIndentAndSpacing", () => {
    expect(equalIgnoringWhitespace("  a  =  1", "a=1")).toBe(true);
    expect(equalIgnoringWhitespace("a = 1", "a = 2")).toBe(false);
  });
});

describe("segmentLine", () => {
  it("segmentLine_should_splitAtTokenAndChangedBoundaries", () => {
    const segs = segmentLine("let x = 1", [{ from: 0, to: 3, className: "kw" }], [{ from: 4, to: 5 }]);
    expect(segs).toEqual([
      { text: "let", className: "kw", changed: false },
      { text: " ", className: undefined, changed: false },
      { text: "x", className: undefined, changed: true },
      { text: " = 1", className: undefined, changed: false },
    ]);
  });

  it("segmentLine_should_keepConcatenationEqualToInput", () => {
    const text = "const a = 'hi'";
    const segs = segmentLine(text, [{ from: 6, to: 7, className: "v" }, { from: 10, to: 14, className: "s" }], [{ from: 5, to: 12 }]);
    expect(segs.map((s) => s.text).join("")).toBe(text);
  });

  it("segmentLine_should_returnNothing_When_LineIsEmpty", () => {
    expect(segmentLine("", [], [])).toEqual([]);
  });
});

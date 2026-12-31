import { computeWebLinks } from "../ghosttyWebLinks";
import { COLS, ghosttyBuffer, type Row } from "./webLinksHarness";

const URL_PART_1 = "https://example.com/" + "a".repeat(COLS - "https://example.com/".length);
const URL_PART_2 = "b".repeat(30);
const FULL = URL_PART_1 + URL_PART_2;

const linksOn = (rows: Row[], y: number) => computeWebLinks(ghosttyBuffer(rows), y);

describe("URL hard-broken by the agent UI (real newline, indented continuation)", () => {
  const rows: Row[] = [[URL_PART_1, false], ["  " + URL_PART_2, false]];

  it("finds the whole URL from the first row and from the continuation row", () => {
    for (const y of [0, 1]) {
      const found = linksOn(rows, y);
      expect(found).toHaveLength(1);
      expect(found[0].text).toBe(FULL);
      expect(found[0].range.start).toEqual({ x: 0, y: 0 });
      expect(found[0].range.end).toEqual({ x: 2 + URL_PART_2.length - 1, y: 1 });
    }
  });

  it("follows a third line", () => {
    const three: Row[] = [[URL_PART_1, false], ["  " + "c".repeat(COLS - 2), false], ["  dd", false]];
    expect(linksOn(three, 2)[0]?.text).toBe(URL_PART_1 + "c".repeat(COLS - 2) + "dd");
  });

  // Known limit: a full-width URL row followed by an indented single word ("  Done.") is indistinguishable from a continuation.
  it("does not glue unrelated lines", () => {
    const short: Row[] = [["see https://example.com/x", false], ["  next line", false]];
    expect(linksOn(short, 0)[0].text).toBe("https://example.com/x");
    const noIndent: Row[] = [[URL_PART_1, false], [URL_PART_2, false]];
    expect(linksOn(noIndent, 0)[0].text).toBe(URL_PART_1);
    const deep: Row[] = [[URL_PART_1, false], ["        " + URL_PART_2, false]];
    expect(linksOn(deep, 0)[0].text).toBe(URL_PART_1);
    for (const tail of ["  and more words", "  - item"]) {
      const afterFullUrl: Row[] = [[URL_PART_1, false], [tail, false]];
      expect(linksOn(afterFullUrl, 0)[0].text).toBe(URL_PART_1);
      expect(linksOn(afterFullUrl, 1)).toHaveLength(0);
    }
    const prose: Row[] = [["x".repeat(COLS), false], ["  " + URL_PART_2, false]];
    expect(linksOn(prose, 1)).toHaveLength(0);
  });
});

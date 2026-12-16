/**
 * Runs the real @xterm/addon-web-links and GhosttyWebLinksAddon's detector on the same buffers and requires the
 * same links (text and cell range). Each case is a place the two could plausibly disagree.
 */
import { COLS, ghosttyLinks, screen, xtermLinks, type Row } from "./webLinksHarness";

const url = (s: string, wrapped = false): Row => [s, wrapped];
const pad = (n: number, ch = "x") => ch.repeat(n);

const cases: Array<[string, Row[], RegExp?]> = [
  ["a plain URL", screen(url("see https://example.com/docs now"))],
  ["trailing sentence punctuation", screen(url("go to https://example.com/a."))],
  ["trailing comma, question and exclamation marks", screen(url("https://a.com/x, https://b.com/y? https://c.com/z!"))],
  ["a URL in parentheses", screen(url("(https://example.com/a)"))],
  ["a markdown link", screen(url("[docs](https://example.com/a/b)"))],
  ["a URL in angle brackets", screen(url("<https://example.com/a>"))],
  ["a URL in quotes", screen(url('"https://example.com/a" and \'https://example.com/b\''))],
  ["an unbalanced closing bracket", screen(url("https://example.com/a)"))],
  ["an IPv6 host", screen(url("http://[::1]:8080/x"))],
  ["userinfo and a port", screen(url("https://user:pw@example.com:8443/p?q=1#f"))],
  ["upper-case scheme", screen(url("HTTPS://EXAMPLE.COM/A"))],
  ["a scheme with no host", screen(url("http:// and https://"))],
  ["non-http schemes", screen(url("mailto:a@b.c ftp://x.org ssh://h javascript:alert(1)"))],
  ["two URLs on a row", screen(url("https://a.com/1 https://b.com/2"))],
  ["a URL wrapped over two rows", screen(url(pad(COLS - 25) + " https://example.com/very"), url("long/path/continues", true))],
  ["a URL wrapped over three rows", screen(url("https://example.com/" + pad(COLS - 20, "a")), url(pad(COLS, "b"), true), url("tail", true))],
  ["a wrapped row that holds whitespace stops the window", screen(url("https://example.com/" + pad(COLS - 20, "a")), url("end of url and then more words", true))],
  ["a wrapped row starting with whitespace does not expand upward", screen(url(pad(COLS, "a")), url(" https://example.com/x", true))],
  ["a URL after wide glyphs", screen(url("日本語 https://example.com/wide"))],
  ["a URL containing wide glyphs", screen(url("https://example.com/日本語/path"))],
  ["emoji before a URL", screen(url("🙂🙂 https://example.com/e 🙂"))],
  ["never-written cells before a URL", screen(url("\0".repeat(10) + "https://example.com/x"))],
  ["never-written cells inside the window", screen(url("a\0\0b https://example.com/x"))],
  ["a wrapped URL whose first row ends in an unwritten cell before a wide glyph", screen(url("https://example.com/" + pad(COLS - 21, "p") + "\0"), url("日end", true))],
  ["a very long wrapped line (2048 character window cap)", screen(url("https://example.com/" + pad(COLS - 20, "a")), ...Array.from({ length: 40 }, () => url(pad(COLS, "b"), true)))],
  ["a written trailing space at a row wrap does not glue the next row on", screen(url("see https://a.com/x".padEnd(COLS, " ")), url("yz", true))],
  ["a custom urlRegex", screen(url("see ftp://files.example.com/a and https://x.org")), /ftp:\/\/[^\s]+/],
  ["empty rows", screen()],
];

describe("GhosttyWebLinksAddon detector vs the real @xterm/addon-web-links", () => {
  it.each(cases.map(([name, rows, regex]) => ({ name, rows, regex })))("finds the same links: $name", ({ rows, regex }) => {
    expect(ghosttyLinks(rows, regex)).toEqual(xtermLinks(rows, regex));
  });

  it("joins a URL across never-written cells at a wrap like xterm, with the correct range (xterm's own range lands past the text)", () => {
    const rows = screen(url("https://a.com/x" + "\0".repeat(COLS - 15)), url("yz", true));
    const [theirs] = xtermLinks(rows);
    const [ours] = ghosttyLinks(rows);
    expect(ours.text).toBe(theirs.text);
    expect(ours.range).toEqual({ start: { x: 0, y: 0 }, end: { x: 1, y: 1 } });
  });

  it("actually finds links in the fixtures (the comparison is not vacuous)", () => {
    const total = cases.filter(([, rows, regex]) => !regex && xtermLinks(rows).length > 0).length;
    expect(total).toBeGreaterThan(15);
  });
});

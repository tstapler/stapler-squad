import { extractHttpUrls, parseSafeHttpUrl, wholeSelectionUrl } from "../selectionLinks";

describe("extractHttpUrls", () => {
  it.each([
    ["see https://example.com/a.", ["https://example.com/a"]],
    ["(https://example.com/a)", ["https://example.com/a"]],
    ["https://example.com/a, then more", ["https://example.com/a"]],
    ["https://en.wikipedia.org/wiki/Go_(game)", ["https://en.wikipedia.org/wiki/Go_(game)"]],
    ["(see https://en.wikipedia.org/wiki/Go_(game)).", ["https://en.wikipedia.org/wiki/Go_(game)"]],
    ["http://localhost:8543/path?x=1&y=2#frag;", ["http://localhost:8543/path?x=1&y=2#frag"]],
    ["http://[::1]:8080/health", ["http://[::1]:8080/health"]],
    ["<https://example.com/x>", ["https://example.com/x"]],
    ["https://a.test https://b.test https://a.test", ["https://a.test", "https://b.test"]],
    ["no links here", []],
  ])("%s", (input, expected) => {
    expect(extractHttpUrls(input)).toEqual(expected);
  });

  it("never returns javascript:, data: or file: URLs", () => {
    expect(extractHttpUrls("javascript:alert(1) data:text/html,x file:///etc/passwd")).toEqual([]);
  });

  it("does not treat a scheme embedded in another scheme's text as http", () => {
    expect(extractHttpUrls("javascript://example.com/%0Aalert(1)")).toEqual([]);
  });
});

describe("parseSafeHttpUrl", () => {
  it("accepts http and https only", () => {
    expect(parseSafeHttpUrl("https://example.com")?.href).toBe("https://example.com/");
    expect(parseSafeHttpUrl("http://[::1]:80/")).not.toBeNull();
    for (const bad of ["javascript:alert(1)", "data:text/html,x", "file:///x", "ftp://x.test", "not a url", ""]) {
      expect(parseSafeHttpUrl(bad)).toBeNull();
    }
  });
});

describe("wholeSelectionUrl", () => {
  it.each([
    ["https://example.com/a", "https://example.com/a"],
    ["  https://example.com/a\n", "https://example.com/a"],
    ["https://example.com/a.", "https://example.com/a"],
    ['"https://example.com/a"', "https://example.com/a"],
    ["(https://example.com/a)", "https://example.com/a"],
    ["<https://example.com/a>", "https://example.com/a"],
    ["(https://example.com/a).", "https://example.com/a"],
    ["(https://example.com/a", null],
    ["(see https://example.com/a)", null],
    ['"https://example.com/long-\npath"', null],
    ["see https://example.com/a", null],
    ["https://example.com/very/long-\npath/continues", null],
    ["https://example.com/a https://example.com/b", null],
    ["javascript:alert(1)", null],
    ["plain", null],
  ])("%j -> %j", (input, expected) => {
    expect(wholeSelectionUrl(input)).toBe(expected);
  });
});

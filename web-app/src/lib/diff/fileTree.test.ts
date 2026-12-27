import { parseDiff } from "@/lib/utils/parseDiff";
import { buildFileTree, filesUnder, matchesFilter, type TreeNode } from "./fileTree";
import { fileContentHash, loadViewed, saveViewed, viewedPaths } from "./viewedFiles";
import { FRESH_BINARY, FRESH_BINARY_REGENERATED, FUNCS_IN_A, FUNCS_IN_B, MODE_ONLY, MODE_ONLY_REVERSED } from "./__tests__/serverDiffs";

const files = (...names: string[]) =>
  parseDiff(names.map((n) => `diff --git a/${n} b/${n}\n--- a/${n}\n+++ b/${n}\n@@ -1,1 +1,1 @@\n-a\n+b`).join("\n") + "\n");

const names = (nodes: TreeNode[]): string[] => nodes.map((n) => n.name);

describe("buildFileTree", () => {
  it("buildFileTree_should_groupByDirectoryDirsFirst", () => {
    const tree = buildFileTree(files("README.md", "src/a.ts", "docs/x.md", "docs/y.md"));
    expect(names(tree)).toEqual(["docs", "src", "README.md"]);
  });

  it("buildFileTree_should_mergeSingleChildDirectoryChains", () => {
    const tree = buildFileTree(files("web-app/src/lib/a.ts", "web-app/src/lib/b.ts"));
    expect(names(tree)).toEqual(["web-app/src/lib"]);
    expect(filesUnder(tree[0]).map((f) => f.index)).toEqual([0, 1]);
  });

  it("buildFileTree_should_keepOriginalIndexWhenFiltering", () => {
    const tree = buildFileTree(files("a/x.ts", "b/y.go"), "y.go");
    expect(filesUnder(tree[0]).map((f) => f.index)).toEqual([1]);
    expect(buildFileTree(files("a.ts"), "zzz")).toEqual([]);
  });

  it("matchesFilter_should_beCaseInsensitive", () => {
    expect(matchesFilter("Src/Foo.ts", "foo")).toBe(true);
    expect(matchesFilter("Src/Foo.ts", "")).toBe(true);
  });
});

describe("viewedFiles", () => {
  beforeEach(() => localStorage.clear());

  it("viewedFiles_should_roundTripPerSession", () => {
    saveViewed("s1", new Map([["a.ts", "h1"]]));
    expect([...loadViewed("s1")]).toEqual([["a.ts", "h1"]]);
    expect(loadViewed("s2").size).toBe(0);
  });

  it("viewedFiles_should_ignoreCorruptStorage", () => {
    localStorage.setItem("ssq.diff.viewed.s1", "{not json");
    expect(loadViewed("s1").size).toBe(0);
  });

  it.each([
    ["an added line moves to another function", FUNCS_IN_A, FUNCS_IN_B],
    ["an untracked binary is regenerated", FRESH_BINARY, FRESH_BINARY_REGENERATED],
    ["only the mode differs", MODE_ONLY, MODE_ONLY_REVERSED],
  ])("fileContentHash_should_change_When %s", (_name, before, after) => {
    const hash = (diff: string) => fileContentHash(parseDiff(diff)[0]);
    expect(hash(after)).not.toBe(hash(before));
  });

  it("viewedPaths_should_dropMarksWhoseContentChanged", () => {
    const marks = new Map([["a", "1"], ["b", "1"], ["gone", "1"]]);
    expect([...viewedPaths(marks, new Map([["a", "1"], ["b", "2"]]))]).toEqual(["a"]);
  });
});

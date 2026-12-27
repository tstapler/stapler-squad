import { parseDiff, buildGutterMarks } from "./parseDiff";

describe("parseDiff", () => {
  it("parses a single-file diff with one hunk", () => {
    const diff = `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,2 +1,2 @@
-old
+new
 context
`;
    const files = parseDiff(diff);
    expect(files).toHaveLength(1);
    expect(files[0].filename).toBe("a.txt");
    expect(files[0].additions).toBe(1);
    expect(files[0].deletions).toBe(1);
  });

  it("returns an empty array for blank content", () => {
    expect(parseDiff("")).toEqual([]);
    expect(parseDiff("   \n")).toEqual([]);
  });
});

describe("buildGutterMarks", () => {
  it("returns an empty map when the file has no diff", () => {
    const diff = `diff --git a/other.txt b/other.txt
--- a/other.txt
+++ b/other.txt
@@ -1,1 +1,1 @@
-old
+new
`;
    expect(buildGutterMarks(diff, "a.txt")).toEqual(new Map());
  });

  it("returns an empty map for blank diff content (untouched file)", () => {
    expect(buildGutterMarks("", "a.txt")).toEqual(new Map());
  });

  it("marks an added line as 'modify' when its hunk also deletes a line", () => {
    const diff = `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,2 +1,2 @@
-old line
+new line
 context
`;
    const marks = buildGutterMarks(diff, "a.txt");
    expect(marks.get(1)).toBe("modify");
    expect(marks.size).toBe(1);
  });

  it("marks an added line as 'add' when its hunk has no deletions", () => {
    const diff = `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,1 +1,2 @@
 context
+added line
`;
    const marks = buildGutterMarks(diff, "a.txt");
    expect(marks.get(2)).toBe("add");
    expect(marks.size).toBe(1);
  });

  it("returns an empty map for a binary-file diff (no @@ hunks, just a 'Binary files differ' marker)", () => {
    const diff = `diff --git a/image.png b/image.png
index 111..222 100644
Binary files a/image.png and b/image.png differ
`;
    expect(() => buildGutterMarks(diff, "image.png")).not.toThrow();
    expect(buildGutterMarks(diff, "image.png")).toEqual(new Map());
  });

  it("marks the line after a pure-deletion hunk as 'delete'", () => {
    const diff = `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,2 +1,0 @@
-removed one
-removed two
`;
    const marks = buildGutterMarks(diff, "a.txt");
    // Pure deletion at the start of the file — clamped to line 1.
    expect(marks.get(1)).toBe("delete");
    expect(marks.size).toBe(1);
  });
});

describe("parseDiff file metadata", () => {
  it("parseDiff_should_detectAddedDeletedRenamedAndBinary", () => {
    const [added, deleted, renamed, binary] = parseDiff(
      [
        "diff --git a/n.ts b/n.ts", "new file mode 100644", "--- /dev/null", "+++ b/n.ts", "@@ -0,0 +1 @@", "+x",
        "diff --git a/d.ts b/d.ts", "deleted file mode 100644", "--- a/d.ts", "+++ /dev/null", "@@ -1 +0,0 @@", "-y",
        "diff --git a/o.ts b/p.ts", "similarity index 90%", "rename from o.ts", "rename to p.ts",
        "diff --git a/i.png b/i.png", "index 1..2 100644", "Binary files a/i.png and b/i.png differ", "",
      ].join("\n"),
    );
    expect(added).toMatchObject({ filename: "n.ts", status: "added", additions: 1 });
    expect(deleted).toMatchObject({ filename: "d.ts", status: "deleted", deletions: 1 });
    expect(renamed).toMatchObject({ filename: "p.ts", oldFilename: "o.ts", status: "renamed", similarity: 90 });
    expect(binary).toMatchObject({ filename: "i.png", binary: true });
  });

  it("parseDiff_should_keepTheWholePath_When_ABinaryPathContainsSpaceBSlash", () => {
    const [f] = parseDiff(["diff --git a/x b/y.png b/x b/y.png", "index 1..2 100644", "Binary files a/x b/y.png and b/x b/y.png differ", ""].join("\n"));
    expect(f.filename).toBe("x b/y.png");
    expect(f.oldFilename).toBeUndefined();
  });

  it("parseDiff_should_acceptHunkHeadersWithOmittedCounts", () => {
    const [f] = parseDiff("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -4 +4 @@\n-a\n+b\n");
    expect(f.changes[0]).toMatchObject({ oldStart: 4, oldLines: 1, newStart: 4, newLines: 1 });
  });

  it("parseDiff_should_keepAddedLinesThatLookLikeFileHeaders", () => {
    const [f] = parseDiff("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1,2 @@\n x\n+++counter\n");
    expect(f.additions).toBe(1);
  });
});

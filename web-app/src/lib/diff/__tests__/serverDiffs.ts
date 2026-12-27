/**
 * Verbatim `GitWorktree.Diff()` output, from the log of
 * TestGitWorktreeDiff_should_PrintGitsOwnHeaderLines_When_WorkingTreeDiffers (session/git).
 */
const lines = (...l: string[]) => l.join("\n") + "\n";

/** `x()` added inside a(). */
export const FUNCS_IN_A = lines(
  "diff --git a/funcs.go b/funcs.go",
  "index 2d58184f0b61a66ffcbe25501a5fc8e1c6143d4c..ce85980ddfd5776750b3272211746c47b85a726c 100644",
  "--- a/funcs.go",
  "+++ b/funcs.go",
  "@@ -1,4 +1,5 @@",
  " func a() {",
  "+\tx()",
  " }",
  " ",
  " func b() {",
);

/** The same line added inside b() instead. */
export const FUNCS_IN_B = lines(
  "diff --git a/funcs.go b/funcs.go",
  "index 2d58184f0b61a66ffcbe25501a5fc8e1c6143d4c..fcabb7602cf4f7829cef5cca7d47cafda2bdab74 100644",
  "--- a/funcs.go",
  "+++ b/funcs.go",
  "@@ -2,4 +2,5 @@ func a() {",
  " }",
  " ",
  " func b() {",
  "+\tx()",
  " }",
);

const freshBinary = (blob: string) =>
  lines(
    "diff --git a/fresh.bin b/fresh.bin",
    "new file mode 100644",
    `index 0000000000000000000000000000000000000000..${blob}`,
    "Binary files /dev/null and b/fresh.bin differ",
  );

export const FRESH_BINARY = freshBinary("f9e371ff2657e5d2bd4389e3b323fe0550e3a860");
export const FRESH_BINARY_REGENERATED = freshBinary("326c7b447072f6507a9ee567b0346ecbb8e30cf7");

export const MODE_ONLY = lines("diff --git a/mode.sh b/mode.sh", "old mode 100644", "new mode 100755");
/** The reverse change: same shape, modes swapped. */
export const MODE_ONLY_REVERSED = lines("diff --git a/mode.sh b/mode.sh", "old mode 100755", "new mode 100644");

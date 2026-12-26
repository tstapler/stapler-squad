export type DiffFileStatus = "added" | "modified" | "deleted" | "renamed";

export interface DiffFile {
  filename: string;
  status: DiffFileStatus;
  /** Pre-rename path; set only when status is "renamed". */
  oldFilename?: string;
  /** Rename similarity percentage from git's `similarity index`. */
  similarity?: number;
  /** git reported "Binary files ... differ" / a binary patch; there are no hunks to render. */
  binary: boolean;
  /** The `index <old>..<new>` blob ids; absent when only the mode changed. */
  blobs?: string;
  /** Git file mode of the new side (old side for a deletion), e.g. "100755". */
  mode?: string;
  additions: number;
  deletions: number;
  changes: DiffHunk[];
}

export interface DiffHunk {
  oldStart: number;
  oldLines: number;
  newStart: number;
  newLines: number;
  lines: DiffLine[];
}

export interface DiffLine {
  type: "add" | "delete" | "context";
  content: string;
  oldLineNumber?: number;
  newLineNumber?: number;
}

/** Applies one pre-hunk header line to `file`; false if the line is not file metadata. */
function applyFileHeader(file: DiffFile, l: string): boolean {
  const mode = /^(?:new file mode|deleted file mode|new mode|index \S+) (\d{6})$/.exec(l)?.[1];
  if (mode) file.mode = mode;
  if (l.startsWith("new file mode")) file.status = "added";
  else if (l.startsWith("deleted file mode")) file.status = "deleted";
  else if (l.startsWith("rename from ")) {
    file.status = "renamed";
    file.oldFilename = l.slice("rename from ".length);
  } else if (l.startsWith("rename to ")) file.filename = l.slice("rename to ".length);
  else if (l.startsWith("similarity index ")) file.similarity = parseInt(l.slice("similarity index ".length));
  else if (l.startsWith("Binary files ") || l.startsWith("GIT binary patch")) file.binary = true;
  else if (l.startsWith("+++")) {
    const match = l.match(/\+\+\+ b\/(.*)/);
    if (match) file.filename = match[1];
  } else if (l.startsWith("index ")) file.blobs = l.split(" ")[1];
  else return l.startsWith("---") || /^(old|new) mode /.test(l);
  return true;
}

/** Old and new path of a `diff --git` line. Equal paths are matched first: a path may itself contain " b/". */
function headerPaths(l: string): [string, string] | null {
  const m = l.match(/^diff --git a\/(.+) b\/\1$/) ?? l.match(/^diff --git a\/(.+) b\/(.+)$/);
  return m ? [m[1], m[2] ?? m[1]] : null;
}

/** Parse unified diff format from git into structured DiffFile objects. */
export function parseDiff(diffContent: string): DiffFile[] {
  if (!diffContent?.trim()) return [];

  const files: DiffFile[] = [];
  const lineList = diffContent.split("\n");
  let currentFile: DiffFile | null = null;
  let currentHunk: DiffHunk | null = null;
  let oldLineNum = 0;
  let newLineNum = 0;

  for (const l of lineList) {
    if (l.startsWith("diff --git")) {
      if (currentFile && currentHunk) currentFile.changes.push(currentHunk);
      if (currentFile) files.push(currentFile);
      const names = headerPaths(l);
      currentFile = { filename: names?.[1] ?? "", status: "modified", binary: false, additions: 0, deletions: 0, changes: [] };
      if (names && names[0] !== names[1]) currentFile.oldFilename = names[0];
      currentHunk = null;
    } else if (!currentHunk && currentFile && applyFileHeader(currentFile, l)) {
      // consumed as per-file metadata (mode lines, rename, binary, ---/+++ paths)
    } else if (l.startsWith("@@")) {
      if (currentFile && currentHunk) currentFile.changes.push(currentHunk);
      const match = l.match(/@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/);
      if (match) {
        currentHunk = {
          oldStart: parseInt(match[1]),
          oldLines: match[2] === undefined ? 1 : parseInt(match[2]),
          newStart: parseInt(match[3]),
          newLines: match[4] === undefined ? 1 : parseInt(match[4]),
          lines: [],
        };
        oldLineNum = parseInt(match[1]);
        newLineNum = parseInt(match[3]);
      }
    } else if (currentHunk && (l.startsWith("+") || l.startsWith("-") || l.startsWith(" "))) {
      if (l.startsWith("+")) {
        currentHunk.lines.push({ type: "add", content: l, newLineNumber: newLineNum++ });
        if (currentFile) currentFile.additions++;
      } else if (l.startsWith("-")) {
        currentHunk.lines.push({ type: "delete", content: l, oldLineNumber: oldLineNum++ });
        if (currentFile) currentFile.deletions++;
      } else {
        currentHunk.lines.push({
          type: "context",
          content: l,
          oldLineNumber: oldLineNum++,
          newLineNumber: newLineNum++,
        });
      }
    }
  }

  if (currentFile && currentHunk) currentFile.changes.push(currentHunk);
  if (currentFile) files.push(currentFile);
  return files;
}

export type GutterMarkType = "add" | "delete" | "modify";

/**
 * Build a map of new-file line number → change type, for gutter decorations
 * on an open file. Pure deletions (no matching added line in the hunk) are
 * marked on the line immediately following the deletion point (hunk.newStart),
 * matching common diff-gutter UX (e.g. VS Code's "removed above" indicator).
 */
export function buildGutterMarks(diffContent: string, filePath: string): Map<number, GutterMarkType> {
  const marks = new Map<number, GutterMarkType>();
  const file = parseDiff(diffContent).find((f) => f.filename === filePath);
  if (!file) return marks;

  for (const hunk of file.changes) {
    const hasAdd = hunk.lines.some((l) => l.type === "add");
    const hasDelete = hunk.lines.some((l) => l.type === "delete");
    for (const l of hunk.lines) {
      if (l.type === "add" && l.newLineNumber !== undefined) {
        marks.set(l.newLineNumber, hasDelete ? "modify" : "add");
      }
    }
    if (hasDelete && !hasAdd) {
      marks.set(Math.max(1, hunk.newStart), "delete");
    }
  }
  return marks;
}

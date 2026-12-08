import type { DiffFile } from "@/lib/utils/parseDiff";

export interface FileNode {
  kind: "file";
  name: string;
  path: string;
  /** Index into the parsed file list (document order), used for scroll/viewed bookkeeping. */
  index: number;
  file: DiffFile;
}

export interface DirNode {
  kind: "dir";
  /** Display name; single-child directory chains are merged ("src/lib/diff"). */
  name: string;
  path: string;
  children: TreeNode[];
}

export type TreeNode = FileNode | DirNode;

/** Case-insensitive substring match on the full path; empty filter matches everything. */
export function matchesFilter(path: string, filter: string): boolean {
  const f = filter.trim().toLowerCase();
  return f === "" || path.toLowerCase().includes(f);
}

/** Groups changed files by directory (dirs first, then alphabetical), merging single-child dir chains. */
export function buildFileTree(files: DiffFile[], filter = ""): TreeNode[] {
  const root: DirNode = { kind: "dir", name: "", path: "", children: [] };
  files.forEach((file, index) => {
    if (!matchesFilter(file.filename, filter)) return;
    const parts = file.filename.split("/");
    let dir = root;
    parts.slice(0, -1).forEach((part, depth) => {
      const path = parts.slice(0, depth + 1).join("/");
      let next = dir.children.find((c): c is DirNode => c.kind === "dir" && c.path === path);
      if (!next) {
        next = { kind: "dir", name: part, path, children: [] };
        dir.children.push(next);
      }
      dir = next;
    });
    dir.children.push({ kind: "file", name: parts[parts.length - 1], path: file.filename, index, file });
  });
  return finish(root.children);
}

function finish(nodes: TreeNode[]): TreeNode[] {
  const sorted = [...nodes].sort((a, b) =>
    a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === "dir" ? -1 : 1,
  );
  return sorted.map((n) => {
    if (n.kind === "file") return n;
    let dir: DirNode = { ...n, children: finish(n.children) };
    while (dir.children.length === 1 && dir.children[0].kind === "dir") {
      const only = dir.children[0];
      dir = { ...only, name: `${dir.name}/${only.name}` };
    }
    return dir;
  });
}

/** File paths under a node, document order within the tree. */
export function filesUnder(node: TreeNode): FileNode[] {
  return node.kind === "file" ? [node] : node.children.flatMap(filesUnder);
}

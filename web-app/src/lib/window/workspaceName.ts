/**
 * User-facing name for a workspace. Storage keeps the legacy "Window N" default
 * names (and the `?window=` URL param) so saved layouts keep working; only the label changes.
 */
export function workspaceDisplayName(name: string): string {
  return name.replace(/^Window (\d+)$/, "Workspace $1");
}

/** Display labels for `names`, in order, with later duplicates suffixed " (2)", " (3)"... so tab labels stay unique. */
export function uniqueWorkspaceLabels(names: string[]): string[] {
  const seen = new Map<string, number>();
  return names.map((name) => {
    const label = workspaceDisplayName(name);
    const count = (seen.get(label) ?? 0) + 1;
    seen.set(label, count);
    return count === 1 ? label : `${label} (${count})`;
  });
}

/** Default name for a new workspace: "Workspace N" with the smallest N >= count+1 not already shown. */
export function nextWorkspaceName(existingNames: string[]): string {
  const taken = new Set(existingNames.map(workspaceDisplayName));
  let n = existingNames.length + 1;
  while (taken.has(`Workspace ${n}`)) n++;
  return `Workspace ${n}`;
}

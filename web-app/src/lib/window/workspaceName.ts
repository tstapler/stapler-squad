/**
 * User-facing name for a workspace. Storage keeps the legacy "Window N" default
 * names (and the `?window=` URL param) so saved layouts keep working; only the label changes.
 */
export function workspaceDisplayName(name: string): string {
  return name.replace(/^Window (\d+)$/, "Workspace $1");
}

# Research: fix-stuck-connecting-animation

## Codebase Investigation

### Root cause confirmed (two related paths)

**Path A — `connectingSessionsFor` does not filter by activeTab**

`web-app/src/app/page.tsx` (line 246-253):
```typescript
const connectingSessionsFor = useCallback(
  ({ root, focusedPaneId }: NamedWindow["paneState"]) =>
    getMountedLeaves(root, focusedPaneId, isNarrow).flatMap((leaf) =>
      leaf.viewKind === "session-detail" && leaf.sessionId
        ? [{ id: leaf.sessionId, title: ... }]
        : [],
    ),
  [getSessionTitle, isNarrow]
);
```

This passes ALL session-detail leaves to `ConnectingPlaceholder`, including those whose
`activeTab` is not `"terminal"`. When the active tab is anything other than `"terminal"`
(info, logs, backlog, files, diff, vcs, browser, artifacts, summary), no `TerminalOutput` is
mounted for that pane, so no connection status is ever published.

**Path B — missing status defaults to "connecting"**

`web-app/src/lib/terminal/terminalConnectionStatus.ts` (line 43-46):
```typescript
/** A session with no published status has no terminal mounted yet, which reads as `connecting`. */
export function useTerminalConnectionStatuses(sessionIds: readonly string[]): TerminalConnectionStatus[] {
  useSyncExternalStore(subscribe, () => version, () => version);
  return sessionIds.map((id) => entries.get(id)?.status ?? "connecting");
}
```

Sessions with no published status return `"connecting"` as the default. Combined with Path A,
this creates the stuck animation.

**Path C — `clearTerminalConnectionStatus` on `TerminalOutput` unmount re-triggers Path B**

`web-app/src/components/sessions/TerminalOutput.tsx` (lines 900-903):
```typescript
useEffect(() => {
  if (shellId || isExternal) return;
  return () => clearTerminalConnectionStatus(effectiveSessionId);
}, [effectiveSessionId, shellId, isExternal]);
```

When a user switches from the terminal tab to another tab, `TerminalOutput` unmounts and
calls `clearTerminalConnectionStatus`, which removes the entry. The placeholder then picks up
the "connecting" default and shows the animation again — permanently, since no `TerminalOutput`
is mounted to publish "connected".

### Key data structures

- `LeafPane.activeTab: SessionDetailTab` — already in pane state, returned by `getMountedLeaves`
- `SessionDetailTab` = `"terminal" | "diff" | "vcs" | "logs" | "info" | "files" | "browser" | "artifacts" | "summary"`
- `ConnectingPlaceholder` only renders when at least one session's status is not `"connected"`
- The `"connected"` status is set when `TerminalOutput` receives its first byte of output
  (`setIsLoadingInitialContent(false)` → `connectionStatus` derived → `setTerminalConnectionStatus`)

### Minimal fix surface

The smallest fix is filtering in `connectingSessionsFor`:

```typescript
const connectingSessionsFor = useCallback(
  ({ root, focusedPaneId }: NamedWindow["paneState"]) =>
    getMountedLeaves(root, focusedPaneId, isNarrow).flatMap((leaf) =>
      leaf.viewKind === "session-detail" && leaf.sessionId && leaf.activeTab === "terminal"
        ? [{ id: leaf.sessionId, title: ... }]
        : [],
    ),
  [getSessionTitle, isNarrow]
);
```

This fixes Path A and Path C simultaneously (sessions on non-terminal tabs are simply excluded
from the placeholder's input, so clearing/defaulting their status is irrelevant).

### Secondary consideration: sticky status

An alternative or complementary fix is to change the semantics of
`clearTerminalConnectionStatus` to publish `"connected"` instead of removing the entry, so
the placeholder doesn't regress when `TerminalOutput` unmounts. This is more defensive but
changes existing semantics. The primary filter fix is safer.

### Existing test coverage

`web-app/src/components/window/__tests__/ConnectingPlaceholder.test.tsx` covers the
placeholder's rendering states. Tests for `connectingSessionsFor` behavior are inside
`page.tsx` and would need new coverage.

`web-app/src/app/page.test.tsx` and `page.test.tsx` contain page-level tests but do not
currently cover the tab-based filtering of the connecting placeholder.

### No backend changes required

This is a pure frontend UX bug. The terminal connection itself is unaffected.

## Related code paths

| File | Relevance |
|------|-----------|
| `web-app/src/app/page.tsx:246-253` | Primary fix location |
| `web-app/src/lib/terminal/terminalConnectionStatus.ts:43-46` | Default "connecting" fallback |
| `web-app/src/components/window/ConnectingPlaceholder.tsx` | Consumer of connection statuses |
| `web-app/src/components/sessions/TerminalOutput.tsx:896-903` | Publisher + cleanup path |
| `web-app/src/lib/pane/paneTypes.ts:6,13` | `SessionDetailTab`, `LeafPane.activeTab` |

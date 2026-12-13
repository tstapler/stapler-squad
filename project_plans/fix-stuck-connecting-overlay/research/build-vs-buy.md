# Build vs. Buy Research: fix-stuck-connecting-overlay

## Problem Statement for This Evaluation
The fix requires: suppressing an overlay for non-active windows that are stuck in "connecting" state due to hidden DOM preventing ResizeObserver from firing. This is a React UI state management and conditional rendering fix.

## Option 1: Existing OSS Library or Framework

**What exists:**
- `react-intersection-observer` / `useInView`: detects element visibility, could be used to detect when a window becomes active. But this is overkill — `active` is already a prop passed into `ConnectingPlaceholder`.
- `@radix-ui/react-portal` or similar: not applicable (the portal is already handled by `WindowsProvider`).
- `react-virtualized` / `react-window`: virtual list implementations that defer mounting invisible items — but here all windows ARE mounted (keep-alive), so virtualizing would defeat the purpose.

**Assessment**: No OSS library is relevant. The problem is a conditional render based on an already-available boolean (`active`), not a capability gap.

| | |
|---|---|
| **Pros** | None — no library addresses this exact problem |
| **Cons** | Unnecessary dependency, adds bundle weight |
| **Verdict** | Not recommended |

## Option 2: SaaS / Managed API

Not applicable. This is a frontend rendering issue. No SaaS solves this.

| | |
|---|---|
| **Verdict** | Not recommended |

## Option 3: LLM-Generated Implementation vs. Battle-Tested Library

The implementation involves:
1. A guard: `if (!active) return null;` or `if (!active && allPending) return null;` in `ConnectingPlaceholder`
2. Optionally: filtering the `sessions` list to exclude sessions that have never published a status to the global store (i.e. their terminal hasn't mounted yet) when `!active`

Both are trivial React patterns with no algorithmic complexity. An LLM-generated implementation is appropriate — there's no "algorithm" to get wrong. The pattern of `if (!active) return null` is the same guard already used in `useConnectingAnnouncements.ts` (line 27).

| | |
|---|---|
| **Pros** | Minimal, targeted change — easily reviewed |
| **Cons** | None |
| **Verdict** | Recommended — build it (1-5 lines of change) |

## Option 4: Fork or Adapt

The existing `useConnectingAnnouncements.ts` already has the correct pattern:
```ts
if (!active) return; // guards the announcement
```

This is not a fork but a direct adaptation: the same pattern applied to the visual overlay in `ConnectingPlaceholder`.

| | |
|---|---|
| **Pros** | Consistent with existing pattern in the same feature area |
| **Cons** | None |
| **Verdict** | Recommended — adapt the existing `active` guard pattern |

## Final Recommendation

**Build** — a 1-5 line targeted change in `ConnectingPlaceholder.tsx`. No new dependencies. The fix adapts the already-present `active` guard pattern from the adjacent accessibility hook (`useConnectingAnnouncements`) to the visual rendering path.

The change is:
```tsx
// ConnectingPlaceholder.tsx
function ConnectingPlaceholder({ sessions, active }: Props) {
  const statuses = useTerminalConnectionStatuses(sessions.map(s => s.id));
  const items = sessions.map((s, i) => ({ ...s, status: statuses[i] }));
  const pending = items.filter(i => i.status !== "connected");
  
  // Suppress overlay for inactive windows — background sessions may never
  // publish a "connected" status because hidden DOM prevents ResizeObserver.
  if (!active || pending.length === 0) return null;
  
  // ... render overlay
}
```

This is the entire fix for the primary bug. Zero new dependencies, zero new tests beyond updating the existing `ConnectingPlaceholder` unit tests to cover `active=false`.

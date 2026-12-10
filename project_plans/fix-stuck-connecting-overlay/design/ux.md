# UX Design: fix-stuck-connecting-overlay

**Date**: 2026-11-30

## Surfaces

This feature has one user-facing surface: the **window grid** in the stapler-squad web UI (mobile remote access, `:8444`), specifically the `ConnectingPlaceholder` overlay rendered per window.

It has no interactive elements added or changed by this fix — the fix suppresses an existing overlay for inactive windows. The existing `RetryButton` for `failed` sessions is unchanged.

---

## Surface 1: Window Grid — Connecting Overlay (before fix)

```
┌───────────────────────────────┐  ┌───────────────────────────────┐
│  Window 1 (active)            │  │  Window 2 (inactive)          │
│  ┌───────────────────────────┐│  │  ┌───────────────────────────┐│
│  │  Connecting Session A...  ││  │  │  Connecting Session B...  ││  ← BUG: should not show
│  └───────────────────────────┘│  │  └───────────────────────────┘│
└───────────────────────────────┘  └───────────────────────────────┘
```

**Problem**: The "Connecting…" overlay appears on ALL windows, including inactive (background) ones where the terminal's `ResizeObserver` never fires because the DOM is hidden. This creates a persistent "broken" appearance for all background windows.

---

## Surface 1: Window Grid — Connecting Overlay (after fix)

```
┌───────────────────────────────┐  ┌───────────────────────────────┐
│  Window 1 (active)            │  │  Window 2 (inactive)          │
│  ┌───────────────────────────┐│  │                               │
│  │  Connecting Session A...  ││  │   [last-known terminal state] │  ← CORRECT
│  └───────────────────────────┘│  │                               │
└───────────────────────────────┘  └───────────────────────────────┘
```

**After fix**: Inactive windows show their last-known state (or empty terminal). Only the active window shows "Connecting…" if its session hasn't connected yet.

---

## Interaction Flow

| Step | User Action | System Response |
|------|-------------|-----------------|
| 1 | User opens session grid with 3 windows | Only Window 1 (active) may show "Connecting…" if cold. Windows 2, 3 show no overlay. |
| 2 | User clicks Window 2 | Window 2 becomes active. If Session B hasn't connected, "Connecting Session B…" appears immediately (same render cycle). Window 1 overlay suppressed. |
| 3 | Session B connects | "Connecting Session B…" disappears. Terminal output visible. |
| 4 | Network interruption (attempt 1-4 of 5) | Active window's overlay reappears briefly. Background windows unaffected. |
| 5 | Connection fails (attempt 5 of 5) | Active window shows "Could not connect to Session B" + Retry button. Background windows unaffected. |

---

## Error States

| Error | Location | Message | Exit Path |
|-------|----------|---------|-----------|
| Session fails to connect | Active window only | "Could not connect to {title}" | Retry button (pre-existing, unchanged) |
| Session stuck connecting (background) | Background window | *(no overlay — by design)* | Becomes visible when user focuses that window |

---

## UX Acceptance Criteria

1. **Background windows show no overlay**: Given a session grid with 2+ windows where only 1 is active, and all sessions have `status="connecting"`, the inactive windows render with no "Connecting…" overlay visible.

2. **Active window overlay works normally**: Given the active window contains a cold session (`status="connecting"`), the "Connecting…" overlay appears and disappears when the session connects.

3. **Window switch shows overlay immediately**: Given Window 2 is inactive (no overlay) with a cold session, when the user clicks Window 2 to focus it, the "Connecting…" overlay appears within the same render cycle (no flicker or delay).

4. **Failed sessions remain accessible**: Given a session has failed (5+ connection attempts), when the user focuses that window, "Could not connect to {title}" with a Retry button is shown (pre-existing behavior, unchanged).

5. **No ARIA regressions**: Screen readers receive no connection announcements for background windows (pre-existing behavior, unchanged — `useConnectingAnnouncements` already guards on `active`).

6. **Keyboard navigation unaffected**: The `ConnectingPlaceholder` has `pointerEvents: none` and does not trap focus. Suppressing it for inactive windows has no keyboard navigation impact.

---

## Summary

1 surface designed. 6 UX acceptance criteria written. The fix is a suppression, not a new interaction — the primary UX concern is ensuring the existing overlay still works correctly for the active window and that the transition on window switch is instant.

# Requirements: Fix Stuck "Connecting..." Animation

## Item
fix-stuck-connecting-animation

## Problem Statement
Sessions in the sessions list (and their window panes) display a persistent
"Connecting..." loading animation/overlay even when they are not actively
connecting. The screenshot shows many sessions stuck in this state simultaneously
on mobile. This creates UI confusion — the user cannot distinguish which sessions
are genuinely connecting vs. already running, stopped, or crashed.

## Scope
Frontend-only bug. The backend has no "connecting" concept in `SessionStatus`;
the label is derived entirely from a UI-side connection-status map.

## Acceptance Criteria

1. Sessions that are `SESSION_STATUS_ACTIVE`, `SESSION_STATUS_STOPPED`,
   `SESSION_STATUS_CRASHED`, or any other non-startup status must not display
   "Connecting..." in the sessions list or window pane overlay after the
   terminal stream has settled (or failed to deliver output).

2. A session that disconnects (stream closes cleanly) before initial scrollback
   completes must transition to a non-"connecting" state rather than staying
   stuck.

3. A session whose `TerminalOutput` has never been mounted in the current page
   lifecycle must not default to "connecting" in `ConnectingPlaceholder` —
   either by using the session's backend `SessionStatus` as a fallback, or by
   treating the absence of a status entry as "unknown/idle" rather than
   "connecting".

4. The fix must not regress the genuine connecting animation shown immediately
   after a new session is created (while the tmux pane is actually starting up).

5. No new always-loading spinners are introduced for sessions that the terminal
   WebSocket pool has not yet connected to.

## Out of Scope
- Backend session-status changes
- Changes to the `SessionStatus` proto enum
- Redesigning the `ConnectingPlaceholder` component structure

# Triage: Cold-resumed backlog:work session sits idle after service restart

**Item:** 5111098c-029d-4c11-8c03-6bc4e2710006  
**Work session:** 03dc4af9-13dc-4510-b440-63a2c6369024

## Root causes

### RC1 — `bootResumeDrivers` gates on `InitialPrompt != ""`

`server/dependencies_instances.go:316–317` skips every session whose
`InitialPrompt == ""`.  Backlog:work sessions are created via
`SessionSpawnOptions.Prompt` (the per-session goal text); `InitialPrompt`
is a *separate* field used only for workflow-scheduler sessions that need
their prompt injected by the driver after spawn.  It is never set for
backlog:work sessions, so `bootResumeDrivers` silently skips them and no
`SessionDriver` goroutine ever starts after a service restart.

Without a driver there is no inactivity nudge, no stuck-detection heartbeat,
and no continuation prompt typed into the terminal.

### RC2 — `reconcileStaleWorkSessions` creates+resolves the stuck row in the same tick

`reconcileStaleWorkSessions` only opens a `BacklogStuckState` row once
`time.Since(lastProgress) >= liveness.MaxWorkSessionStaleness` (2 h).  On
the first tick after that threshold the row is created AND
`remediateStaleWorkWithBackoffGate` runs AND resolves it — all in the same
heartbeat — leaving `get_backlog_stuck_report` empty and hiding the problem
from operators.

## Acceptance criteria

| # | Criterion | How to verify |
|---|-----------|---------------|
| 1 | `bootResumeDrivers` calls `StartSessionDriver` for an active session whose `InitialPrompt == ""` and whose program is `claude --resume <uuid>` | Unit test `TestBootResumeDrivers_StartsDriver_WhenInitialPromptEmpty` in `server/` passes: `go test ./server/ -run TestBootResumeDrivers` |
| 2 | A cold-resumed backlog:work session with an idle terminal receives a continuation prompt from the driver within its first inactivity nudge interval | Test in `session/driver/` or integration test passes: `go test ./session/driver/ -run TestColdResumedBacklogSession_ReceivesContinuationPrompt` |
| 3 | A `BacklogStuckState` row opened for `stale_work` by `reconcileStaleWorkSessions` is not resolved in the same heartbeat tick it was created — it remains open and visible in `get_backlog_stuck_report` | Unit test in `session/backlog/` calls `reconcileStaleWorkSessions` on a stale driverless session and asserts the row is still open after the call returns: `go test ./session/backlog/ -run TestReconcileStaleWorkSessions_RowPersistsAfterFirstTick` |
| 4 | Service startup logs "Starting session driver" (or equivalent) for a cold-resumed backlog:work session with `InitialPrompt == ""`, not a silent skip | Confirm in `~/.stapler-squad/logs/staplersquad.log` after restart with a known idle work session in the DB; no "skipping bootResume" line and a "starting driver" line is present for the session ID |

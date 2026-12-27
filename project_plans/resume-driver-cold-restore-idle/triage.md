# Triage: Autonomous work session cold-restored with --resume sits idle

**Item:** 5111098c-029d-4c11-8c03-6bc4e2710006  
**Work session:** 03dc4af9-13dc-4510-b440-63a2c6369024  
**Triage date:** 2026-12-26

## Root Causes

### Defect 1 — `bootResumeDrivers` skips backlog:work sessions
`server/dependencies_instances.go:317` gates on `inst.InitialPrompt != ""`.
Backlog:work sessions never set `InitialPrompt`; they use `SessionSpawnOptions.Prompt`
(passed at spawn time, not persisted on `Instance`). After a cold restore, the guard
always fires and no `SessionDriver` goroutine starts, leaving the session at an empty
prompt forever.

Fix: extend `bootResumeDrivers` to also call `driver.StartSessionDriver` for instances
with a non-empty `ConversationUUID` (regardless of `InitialPrompt`), using
`instance.BuildContinuationPrompt` (`session/instance/retry_state.go:199`) to supply
a task-specific prompt; fall back to `driverInitialPrompt` when history is unavailable.

### Defect 2 — 2h detection blind window
`reconcileStaleWorkSessions` (`session/backlog/backlog_lifecycle_stale.go:64`) only
opens a `BacklogStuckState` row after `liveness.MaxWorkSessionStaleness` (2h). A
driver-less Active work session is invisible to the stuck report for the full 2h window.

Fix: add a defence-in-depth check that opens a stuck row for any Active backlog:work
session that has no registered driver goroutine and has been Active for more than 50 min.

## Acceptance Criteria

See acceptance_criteria.json in this directory.

# Triage: Autonomous work session cold-restored with --resume sits idle

## Summary

A cold-restored autonomous backlog:work session sits idle indefinitely after service restart.
Root cause: `bootResumeDrivers` (Step 7.5, `server/dependencies_instances.go:316`) gates on
`inst.InitialPrompt != ""`, but backlog:work sessions built with `SessionSpawnOptions.Prompt`
(the `--prompt` CLI arg) leave `InitialPrompt` empty. No `SessionDriver` goroutine starts,
so there is no nudge, no inactivity restart, and no continuation prompt injected into the
resumed `claude --resume <uuid>` process. A secondary defect: `reconcileStaleWorkSessions`
(`session/backlog/backlog_lifecycle_stale.go`) marks a stuck row only after
`MaxWorkSessionStaleness = 2 * time.Hour` with no heartbeat, so the session is undetected
until that threshold is passed.

## Root Cause

| File | Line | Defect |
|---|---|---|
| `server/dependencies_instances.go` | 317 | `if inst.InitialPrompt == ""` skips backlog:work sessions that use `Prompt` (not `InitialPrompt`) |
| `session/backlog/liveness/staleness.go` | 24 | `MaxWorkSessionStaleness = 2 * time.Hour` — too long to surface a post-restart idle as stuck |

## Acceptance Criteria

1. `bootResumeDrivers` must start a `SessionDriver` for any Active/non-Paused/non-Stopped/
   non-Hibernated session that has a non-empty `Prompt` field (backlog:work cold-resume path),
   not only when `InitialPrompt` is non-empty. A unit test covering a
   cold-restored session with `Prompt != ""` and `InitialPrompt == ""` must assert that
   `driver.StartSessionDriver` is called.

2. When a service restart leaves a backlog:work session Active but idle (no terminal output,
   no driver heartbeat), `reconcileStaleWorkSessions` must create an open `StuckReasonStaleWork`
   row within the configured staleness window (currently 2 h but should be capped lower post-
   restart). The stuck row must appear in `get_backlog_stuck_report` within that window.

3. After fix, a cold-restored `--resume`-only work session (no `InitialPrompt`, non-empty
   `Prompt`) must receive a continuation prompt typed into its pane — confirming the driver
   started and followed its normal "undelivered initial prompt" path.

## Tasks

- **backend**: In `bootResumeDrivers`, extend the guard to also start a driver when
  `inst.Prompt != ""` (the CLI-arg / backlog:work path) and the session is Active.
- **backend**: Add a unit test in `server/dependencies_steps_order_test.go` (or a new
  `boot_resume_drivers_test.go`) asserting that `StartSessionDriver` is called for a
  session with `Prompt != ""` and `InitialPrompt == ""` and status `Active`.
- **backend**: Evaluate whether `MaxWorkSessionStaleness` should be tightened for
  sessions that were last active before the most-recent service start time (a
  post-restart-idle fast path), or if the existing 2 h threshold is acceptable.
- **test**: Add an integration/e2e scenario that simulates a service restart mid-session
  for a backlog:work session carrying only `Prompt`, and asserts the driver resumes and
  types a continuation prompt.

# Stuck-Loop Detection: Trip on Repeated Identical Actions, Errors, or Diffs

**Item ID**: fd4cbbe3-99c1-4db2-a5be-48f697b36027  
**Project name (kebab)**: `stuck-loop-detection`

## Problem

Autonomous backlog sessions sometimes enter behavioral loops where the agent repeats
identical tool calls, encounters the same errors, or ping-pongs between two states
without making progress. The existing stall detector catches *time-based* inactivity
but misses *behavioral* repetition: a session calling `Bash("pytest")` → FAIL →
`Edit(file)` → `Bash("pytest")` → FAIL → … is *active* (never triggers stall) yet
makes no actual progress.

This mirrors the OpenHands StuckDetector (issue #6240), which trips when thresholds
pass for identical observations within a sliding window.

## Proposed Solution

Add a session-level in-memory loop detector that runs in the autonomous driver loop,
reads tool-call events from the per-session conversation JSONL, fingerprints each
(tool_name + serialized_input + worktree_diff_hash), and trips on three distinct
pattern types. On trip: steer once with a changed-approach prompt; if the loop
continues, park with `end_reason stalled_no_progress` and notify the owner.

## Acceptance Criteria

### AC1 — New StuckReason
`session/domain/backlog.go` gains `StuckReasonRepeatedLoop StuckReason = "repeated_action_loop"`.
It is added to the allStuckReasons slice and the ValidAutonomousStuckReasons set.

### AC2 — Pure detection functions
A new file `session/driver/loop_detector.go` (or similar) exposes pure, table-driven
functions:
- `IsIdenticalActionLoop(fingerprints []string, threshold int) bool` — trips when
  the most recent N fingerprints contain 4+ identical entries.
- `IsIdenticalErrorLoop(errorTexts []string, threshold int) bool` — trips when 3+
  of the most recent N errors are identical.
- `IsPingPongLoop(fingerprints []string, threshold int) bool` — trips when 6+
  consecutive alternating pairs appear (A B A B A B…).

Default thresholds follow OpenHands: `IdenticalActionThreshold = 4`,
`IdenticalErrorThreshold = 3`, `PingPongThreshold = 6`.

### AC3 — Sliding window in driver
The autonomous driver loop (or `AutonomousStallNudge`'s counterpart) maintains an
in-memory ring buffer of ≤20 recent action fingerprints and ≤10 recent error strings
per session. The buffer is not persisted; it resets when the driver goroutine restarts.

### AC4 — Event source: conversation JSONL tool_use blocks
Fingerprints are extracted from the per-session `~/.claude/projects/<hash>/<session-id>.jsonl`
file by parsing assistant `tool_use` content blocks. A new helper in `session/claudeproc`
returns `[]ToolUseBlock{Name, InputJSON string}` from the last N lines of a conversation
file without loading the entire file (using the existing `ReadLastNMessagesFromFile`
pattern). The diff component (worktree diff hash) is computed via `git.DiffHashBetween`
at detection time; an empty diff hash is treated as "unknown" and excluded from the
fingerprint hash to avoid false positives when the agent is just reading.

### AC5 — Steer-once-then-park behavior
On first trip:
1. Acquire the session's write lease.
2. Type a fixed steer prompt: *"You appear to be repeating the same action without
   making progress. Take a step back, reconsider your approach, and try a meaningfully
   different strategy."*
3. Record the steer in a session-scoped boolean flag `loopSteerDelivered` (in-memory).

On subsequent trip after steer was already delivered:
1. Call `MarkStuck(ctx, inst, StuckReasonRepeatedLoop, context)` to persist the stuck
   state with the loop evidence string as context.
2. Stop the driver (return from the driver goroutine).
3. Fire an owner notification with the same machinery used by `SteerFailed`.

### AC6 — NudgeKindLoop outcome tracking
`session/nudgeoutcomes/nudge_outcomes.go` gains `NudgeKindLoop NudgeKind = "loop"`.
Both the steer delivery and the park step record outcomes via `RecordNudgeOutcome`.

### AC7 — Thresholds reach the runner (OpenHands #6240 lesson)
Default thresholds are exposed as `config.LoopDetectionConfig` fields with sane
defaults, not buried in constants. The config is loaded by the driver. If the config
is unset, the defaults apply; the detector is never silently disabled.

### AC8 — Review-round variant: reuse IsRepeatedFailure
The review-round repetition detection (identical `DiffHash` on successive FAILs)
continues to use the existing `IsRepeatedFailure` / `IsFlakyVerdictFlipFlop` logic.
No changes to that path. This item adds only the in-session action loop detector.

### AC9 — Tests
- Unit tests for all three pure detection functions covering boundary conditions
  (exactly at threshold, one below, one above, empty input, mixed unique+duplicate).
- Driver integration test: inject a mock conversation file with 4 identical tool_use
  blocks; verify the detector trips and the steer text is delivered.
- Outcome-recorder test: `NudgeKindLoop` is recorded on trip and park.

### AC10 — No new ent schema fields
The existing `BacklogStuckState` schema (resolve-in-place, `(item_id, reason)` unique
index) accommodates `StuckReasonRepeatedLoop` without any migration.

## Out of Scope

- UI for displaying loop detection history (existing stuck-state visibility surfaces it).
- Persistent loop evidence across driver restarts (in-memory buffer only).
- Detection for non-Claude-Code agents (Aider, OpenCode) unless their conversation
  files share the same JSONL format.
- Cross-session deduplication of identical loops.

# Research: Stuck-Loop Detection

## Existing Infrastructure

### StuckReason domain (session/domain/backlog.go)
18+ reason constants; none for in-session action loops. The closest are:
- `StuckReasonSteerFailed` ("steer_failed") — steer typed but session didn't recover
- `StuckReasonRepeatedNoopDispatch` ("repeated_noop_dispatch") — item-level no-op
  dispatch, not in-session action repetition

New: `StuckReasonRepeatedLoop = "repeated_action_loop"` fits the existing pattern.

### BacklogStuckState ent schema (session/ent/schema/backlog_stuck_state.go)
Resolve-in-place model with `(item_id, reason)` unique index. No schema change needed;
any StuckReason string is stored as-is. Existing fields (`context`, `remediation_attempts`,
`first_detected_at`, `notified_at`) are all reusable.

### Pure decision functions (session/backlog/stuck/decisions.go)
Table-driven pure functions with no DB dependencies: `IsRepeatedFailure`,
`IsBouncing`, `IsMultiReasonEscalated`, etc. The new loop detection functions follow
this exact pattern and belong in the same style (new file or added to this one).

### Stall nudge (session/autonomous/autonomous_stall_nudge.go)
`NudgeStalledAutonomousSession(ctx, inst, claim)` acquires write lease and types fixed
text. The loop steer reuses this delivery mechanism with different text. The
`loopSteerDelivered` flag mirrors the stall nudge's own one-shot guard.

### Driver stall verdict (session/driver/driver_stall.go)
Enum: `stallWithinBudget`, `stallRestart`, `stallNeedsAttention`, `stallPaneDead`.
Pure `decideStall(stallEvidence) stallVerdict`. The loop detector follows this same
verdict + evidence pattern rather than extending `stallVerdict` (separate concern).

### NudgeOutcomeRecorder (session/nudgeoutcomes/nudge_outcomes.go)
Only two `NudgeKind` values: `"stall"` and `"diagnose"`. Need `NudgeKindLoop = "loop"`
for the loop steer and park outcomes.

### DiffHash (session/storage.go, session/backlog/stuck/decisions.go)
`ComputeCurrentDiffHash(ctx, itemID)` calls `git.DiffHashBetween(repoPath, baseSHA, headSHA)`.
Used in `IsRepeatedFailure` to guard against flip-flop on the same diff. For loop
detection, we call `git.DiffHashBetween` directly on the worktree at detection time
(the item ID is not needed; we have the worktree path from the Instance).

### Conversation JSONL parsing (session/claudeproc/history_detector.go)
`ReadLastNMessagesFromFile(path, n)` returns `[]ClaudeConversationMessage{Role, Content}`.
`Content` is a flattened string — structured tool_use blocks are not exposed.
`ConversationMessage.Content` is `interface{}`, so the raw JSON can be re-parsed.

**Gap**: No exported function extracts structured `tool_use` blocks with Name + Input.
Need a new function `ReadLastNToolUseBlocks(path string, n int) ([]ToolUseBlock, error)`
in `session/claudeproc`, using the same efficient reverse-read as `ReadLastNMessagesFromFile`.

### ClaudeHistory per-session file (session/claudehistory/history.go)
`FindConversationFilePath(ctx, sessionID)` locates `~/.claude/projects/<hash>/<session-id>.jsonl`.
`GetMessagesFromConversationFile(sessionID, limit)` calls `ReadLastNMessagesFromFile`.
An analogous `GetToolUseBlocksFromConversationFile(sessionID, limit)` would call
the new `ReadLastNToolUseBlocks` function.

## Key Design Questions

### Q1: Where does the ring buffer live?
Options:
- In `Instance` (via a new private field set by the driver): reuses the actor/snapshot
  machinery but adds per-instance state.
- In the driver goroutine as a local variable: simpler, fully in-memory, no instance
  coupling. Preferred for the initial implementation; the buffer is intentionally not
  persisted.

**Decision**: Local variable in the driver goroutine. Reset on driver restart (intentional
— a restart should give the agent a fresh start).

### Q2: Fingerprint hash formula
SHA256(tool_name + "\x00" + canonical_input_json + "\x00" + diff_hash)
- `canonical_input_json`: sort keys before serializing to avoid hash mismatches from
  map iteration order.
- `diff_hash`: `""` if the worktree has no uncommitted changes (clean state); excluded
  from the hash (`""` → no diff component) to avoid false negatives.

### Q3: Ping-pong detection algorithm
Check whether the last 6+ fingerprints alternate between exactly two distinct values
(ABABAB…). A naïve O(N) scan over the last K fingerprints suffices given K ≤ 20.

### Q4: Error text extraction
For the error variant: extract the last N `tool_result` blocks whose content contains
a recognized error signal (non-zero exit code text, exception stack trace prefix). A
simple pattern match (e.g. `exit status`, `Error:`, `Traceback`) is sufficient.

### Q5: Interaction with existing stall nudge
The loop detector checks first; if it trips, the driver does NOT also count the
session as stall-idle. `stallWithinBudget` is returned for the stall check to prevent
double-nudging.

### Q6: OpenHands #6240 threshold-reaching lesson
OpenHands had thresholds defined as constants that never reached the actual detector.
In this codebase, the config struct `retrypolicy.RetryPolicy` already carries
per-instance tunable fields. Extend `config.RetryPolicyConfig` with:
```
LoopIdenticalActionThreshold int  // default 4
LoopIdenticalErrorThreshold  int  // default 3
LoopPingPongThreshold        int  // default 6
```
These flow through the existing config loading path so they can be overridden.

## Risk Assessment

| Risk | Likelihood | Mitigation |
|---|---|---|
| Conversation JSONL path not found (agent never ran, or non-Claude agent) | Low | Treat as "no tool calls available" → loop not detected, no false positive |
| Input JSON map ordering causes false mismatches | Medium | Canonical JSON encoding (sort keys) in fingerprint |
| Large input JSON (e.g. Write with 10k-line file) causes expensive hashing | Low | Hash only tool_name + first 512 bytes of input JSON |
| Loop fires on legitimate repeated runs (e.g. `Bash("make test")` legitimately repeated) | Low | Threshold 4 is high enough; diff hash component differentiates runs where code changed |
| Steer text fails to deliver (write lease busy) | Low | Same skip-if-lease-busy pattern as existing stall nudge; park on next trip instead |

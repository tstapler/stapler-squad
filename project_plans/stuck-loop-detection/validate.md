# Validation: Stuck-Loop Detection Plan

## Adversarial Review

### Challenge 1: "ClaudeConversationMessage.Content is a flattened string — structured tool_use blocks aren't there"
**CONFIRMED RISK.** `ExtractMsgContent` in `session/claudeproc/history_detector.go:470`
converts the `interface{}` content to a string (checked by reading the function).
The raw JSONL has the structured `tool_use` array, but the existing exported API loses
it. Plan Phase 2 adds `ReadLastNToolUseBlocks` that re-parses the raw `ConversationMessage.Content`
(which IS `interface{}`, not yet flattened at the JSON level) before `ExtractMsgContent`
is called. The raw reverse-reader processes lines before calling `ExtractMsgContent`, so
the new function can branch before the flattening step. **Mitigated.**

### Challenge 2: "The diff hash changes every time the agent writes anything — won't that make identical fingerprints impossible?"
Partially true for the full (tool + args + diff) fingerprint. This is intentional:
if the diff changed, the agent made real progress, and the same tool call is not a
loop. However, the error loop variant uses error text only (no diff hash). And for
the action loop: if the agent calls `Bash("pytest")` → FAIL → `Edit` (changes diff)
→ `Bash("pytest")` → FAIL again on the SAME failure, the diff IS different on the
second pytest call. So the fingerprint won't match if the edit actually changed the
file. Only if the edit had no effect does the fingerprint match. This is exactly the
desired behavior. **Not a defect.**

### Challenge 3: "Driver goroutine calls the conversation file on every tick — file I/O in the hot loop"
The plan calls `ReadLastNToolUseBlocks` after each tool call, not on every inactivity
tick. Tool calls complete at most a few times per minute for Claude Code. The
reverse-read reads at most N=20 lines from the end of the file (not the full file).
At typical conversation file sizes, this is <10ms. **Acceptable.**

### Challenge 4: "The noarchivedrevival rule — MarkStuck might revive an archived session"
`MarkStuck` creates/updates a `BacklogStuckState` row; it does NOT call `Start()` or
`RecoverFromStopped()`. The `noarchivedrevival` rule only covers `Start(false)`,
`RecoverFromStopped()`, `restartForRetry(...)`, etc. `MarkStuck` is not in that set.
The driver goroutine itself should check `inst.IsArchived()` before calling `MarkStuck`
(consistent with the driver's existing archival guard at the top of its loop).
**Not a defect; needs one archival guard in the trip path.**

### Challenge 5: "NudgeKindLoop — will adding it break the existing nudge_outcome_total metric cardinality?"
The `NudgeOutcomeRecorder` is a simple `map[nudgeOutcomeKey]int64`. Adding a new
`NudgeKind` value adds new label combinations to the OTel counter, which is an
additive change. No existing dashboards filter by exact `kind` values (they aggregate).
**No breakage.**

### Challenge 6: "Phase 5 notification wiring — does ValidAutonomousStuckReasons actually gate notifications?"
Grep result: `StuckReasonRepeatedNoopDispatch` and `StuckReasonSteerFailed` are both
in `ValidAutonomousStuckReasons`. The notification reconciler iterates over
`ValidAutonomousStuckReasons` to decide which open rows to notify on. Since
`StuckReasonRepeatedLoop` is planned to be added to that set, notification fires
automatically. **Confirmed correct.**

### Challenge 7: "Ping-pong at exactly 6 is very specific — what if the pattern is ABABAB followed by ABABAB?"
The detector checks the last K entries in the ring. If the ring cap is 20 and there are
12 alternating entries (ABABABABABABAB), the last 6 all meet the ping-pong criterion.
The detector should check the last `threshold` entries (not exactly `threshold`),
meaning once 6 alternating pairs appear, it stays tripped on each subsequent append.
This is correct behavior. **Not a defect.**

### Challenge 8: "make gazelle — will the new ToolUseBlock type in claudeproc need a BUILD.bazel update?"
Yes. `session/claudeproc` has an existing `BUILD.bazel`. Adding a new exported type
in a new file requires `make gazelle` to update `srcs`. The plan already calls this
out. The leaf-packages rule requires that `session/claudeproc` doesn't appear in the
boundaries.txt with a `!session/claudeproc` exclusion for driver (it's downstream).
Checking: `claudeproc` is not a leaf in the current sense (it's already imported by
`claudehistory`), so no new depguard row is needed. **Requires `make gazelle` only.**

## Open Questions for Owner

1. **Steer text**: The proposed text ("You appear to be repeating the same action…")
   is different from the existing stall nudge. Should it explain which pattern was
   detected (e.g., "4 identical Bash calls")? More specific = more actionable, but
   also more complex to generate.

2. **Non-Claude agents**: The conversation file format is Claude-specific. Should the
   feature be a no-op for sessions with `Program = "aider"` or `"opencode"`, or should
   we add a parser for their conversation formats?

3. **Ring buffer reset on steer**: After the steer is delivered, should the ring buffer
   be cleared (giving the agent a fresh window to prove it changed behavior) or kept
   (so a persistent loop is caught faster on the second trip)?

## Verdict

Plan is internally consistent and correctly targets existing infrastructure. The main
implementation risk (Phase 2 conversation JSONL parsing) is well-understood and
isolated to `session/claudeproc`. The behavior change (Phase 4) is guarded behind
the high default thresholds. No schema migration required. Estimated complexity: **medium**
(~5 files changed substantively; pure functions + ring buffer + one new parser).

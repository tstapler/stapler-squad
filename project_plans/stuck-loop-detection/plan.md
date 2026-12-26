# Implementation Plan: Stuck-Loop Detection

## Phased Approach

### Phase 1 — Domain and pure functions (no behavior change)
**Files touched**: `session/domain/backlog.go`, `session/nudgeoutcomes/nudge_outcomes.go`,
`session/driver/loop_detector.go` (new), `session/driver/loop_detector_test.go` (new)

1. Add `StuckReasonRepeatedLoop StuckReason = "repeated_action_loop"` to
   `session/domain/backlog.go`. Add to `allStuckReasons` and `ValidAutonomousStuckReasons`.
2. Add `NudgeKindLoop NudgeKind = "loop"` to `session/nudgeoutcomes/nudge_outcomes.go`.
3. Create `session/driver/loop_detector.go` with:
   - `LoopThresholds` struct (IdenticalAction, IdenticalError, PingPong fields; defaults 4/3/6)
   - `ActionFingerprint(toolName, inputJSON, diffHash string) string` — SHA256-based hash
   - `IsIdenticalActionLoop(fingerprints []string, threshold int) bool`
   - `IsIdenticalErrorLoop(errorTexts []string, threshold int) bool`
   - `IsPingPongLoop(fingerprints []string, threshold int) bool`
4. Full unit tests for all three detectors: boundary (threshold-1, threshold, threshold+1),
   empty input, all-unique, mixed unique+duplicate.

**Gate**: `make test ./session/driver/...` passes; no behavior change.

### Phase 2 — Conversation JSONL tool_use parsing
**Files touched**: `session/claudeproc/history_detector.go`,
`session/claudeproc/history_detector_test.go`, `session/claudehistory/history.go`

1. Add `ToolUseBlock{Name, InputJSON string}` type to `session/claudeproc`.
2. Add `ReadLastNToolUseBlocks(path string, n int) ([]ToolUseBlock, error)` using the
   existing reverse-read pattern. Parse the raw `content` array for `{"type":"tool_use"}`
   blocks; cap `InputJSON` at 512 bytes to bound fingerprint cost.
3. Add `GetToolUseBlocksFromConversationFile(sessionID string, limit int)` to
   `session/claudehistory/history.go` delegating to the new claudeproc function.
4. Tests with synthetic JSONL fixtures (tool_use and tool_result blocks).
5. Run `make gazelle` after adding new types; verify BUILD.bazel is clean.

**Gate**: `make test ./session/claudeproc/... ./session/claudehistory/...` passes.

### Phase 3 — Config wiring
**Files touched**: `config/config.go` (or the RetryPolicy config struct),
`session/retrypolicy/retrypolicy.go`

1. Add `LoopIdenticalActionThreshold`, `LoopIdenticalErrorThreshold`,
   `LoopPingPongThreshold` int fields to `config.RetryPolicyConfig` with json tags.
   Zero-value means "use default" (mirror existing `InteractiveStallTimeoutOrDefault` pattern).
2. Add `LoopThresholdsOrDefault() LoopThresholds` accessor.
3. No config file changes needed; defaults apply when unset.

**Gate**: `go build ./...` clean.

### Phase 4 — Driver integration: ring buffer + steer-once-then-park
**Files touched**: `session/driver/session_driver.go`,
`session/autonomous/autonomous_stall_nudge.go` (or new sibling file),
`session/driver/session_driver_attempt_test.go`

1. In the autonomous driver loop, allocate a `loopState` local struct:
   ```go
   type loopState struct {
       fingerprints    []string  // ring, cap 20
       errors          []string  // ring, cap 10
       steerDelivered  bool
   }
   ```
2. After each tool call completes (extract from conversation file via Phase 2 helpers),
   append new fingerprints to rings (drop oldest when at cap).
3. After each ring append, call `IsIdenticalActionLoop`, `IsIdenticalErrorLoop`,
   `IsPingPongLoop` with the config thresholds.
4. On trip:
   - If `!steerDelivered`: attempt write-lease steer; set `steerDelivered = true`;
     record `NudgeKindLoop / NudgeOutcomeDelivered`.
   - If `steerDelivered`: call `MarkStuck(..., StuckReasonRepeatedLoop, evidence)`;
     stop the driver; record `NudgeKindLoop / NudgeOutcomeRestartFailed` (or a new
     `NudgeOutcomeParked` label).
5. Add driver integration test: synthetic JSONL with 4 identical tool_use blocks →
   verify steer text typed once → verify second trip parks.

**Gate**: `make test ./session/driver/... ./session/autonomous/...` passes.

### Phase 5 — Notification wiring
**Files touched**: wherever `StuckReasonSteerFailed` triggers owner notification
(the existing `notifyVerdictSteerFailed` path or its equivalent in the reconciler).

The existing stuck-state reconciler already fires owner notifications for open stuck
rows. Since `StuckReasonRepeatedLoop` is in `ValidAutonomousStuckReasons`, notification
fires through the same path with no additional changes. Verify by confirming
`notifyVerdictSteerFailed`'s caller iterates `ValidAutonomousStuckReasons`.

**Gate**: manual inspection; no test change needed unless the reconciler has an
explicit allowlist.

## File Map

| File | Change |
|---|---|
| `session/domain/backlog.go` | +1 StuckReason constant, +2 slice entries |
| `session/nudgeoutcomes/nudge_outcomes.go` | +1 NudgeKind constant |
| `session/driver/loop_detector.go` | new: pure functions + LoopThresholds |
| `session/driver/loop_detector_test.go` | new: unit tests |
| `session/claudeproc/history_detector.go` | +ToolUseBlock type, +ReadLastNToolUseBlocks |
| `session/claudeproc/history_detector_test.go` | extended |
| `session/claudehistory/history.go` | +GetToolUseBlocksFromConversationFile |
| `config/config.go` | +3 LoopDetection threshold fields + accessor |
| `session/driver/session_driver.go` | +loopState local, ring appends, trip handling |
| `session/driver/session_driver_attempt_test.go` | +integration test |

## Leaf-Package Compliance
- `session/driver/loop_detector.go` imports only stdlib + `crypto/sha256` + `encoding/json`.
  No new cross-package dependencies introduced in the pure functions.
- Phase 2 claudeproc additions import only stdlib (consistent with the rest of the package).
- No new leaf package required; the loop detector lives inside the existing `driver` package.

## Bazel
- `make gazelle` after Phase 2 (new type in `claudeproc`) and after Phase 4 (if any
  new test helpers are added). No new `//session/<leaf>:go_sources` entries needed
  since no new package is created.

## Rollout
- Behind no feature flag initially; the thresholds are high enough (4/3/6) that false
  positives on legitimate repeated runs are unlikely.
- If false positives occur in production: lower detection confidence by raising
  thresholds in `config.json`; thresholds are runtime-configurable without a code change.

# Validation: diff-budget-size-gate

## AC Traceability

| AC | Implementation Location | Testable Signal |
|----|------------------------|-----------------|
| AC1 — split fires when over threshold | `TriggerTriage` split gate call | `TestTriggerTriage_SplitGate_AboveThreshold` asserts no headless session started, N siblings created |
| AC2 — original stuck, siblings created via `CreateBacklogItem` | `splitOversizedItem` | `TestSplitOversizedItem_CreatesCorrectSiblingCount` |
| AC3 — scope estimation with and without git diff | `estimateItemScope` | `TestEstimateItemScope_GitDiff` and `TestEstimateItemScope_TextProxy` |
| AC4 — config keys with defaults and validation | `config.Config` | `TestConfig_TriageSplitThresholds_DefaultsAndValidation` |
| AC5 — sibling field inheritance | `siblingDescription`, `siblingTitle`, field copy in `splitOversizedItem` | `TestSplitOversizedItem_SiblingFieldInheritance` |
| AC6 — idempotency guard | `StuckReasonOversizedScope` check at top of split path | `TestTriggerTriage_SplitGate_NoReSplit` |
| AC7 — notification + log | `notifySplit` mirroring `notifyReworkCapHit` | Verified via event-bus fake in integration test |
| AC8 — unit test coverage | `backlog_item_scope_test.go`, `backlog_item_split_test.go` | All named test cases |
| AC9 — `make quick-check` clean | CI gate | Local run before PR |

## Edge Cases Verified in Plan

- **Item with 0 ACs, above line threshold:** splits into N=2 siblings, each with full original description + "no ACs" note — handled in `partitionACs` with len(ACs)=0 path
- **Item with 1 AC, N=3:** sibling 0 gets the AC, siblings 1-2 get none — round-robin produces this naturally; no panic
- **go-git fails (repo not cloned, missing ref):** `estimateItemScope` logs `Warn`, sets `Source="text_proxy"`, continues — explicit error return handling
- **Item already has `StuckReasonOversizedScope`:** idempotency guard short-circuits before any new siblings are created
- **Threshold set to 0 in config:** `config.Validate()` returns an error, startup fails with clear message — same pattern as `HeadlessTriageMaxTurns` validation
- **N=1 from ceiling calculation** (scope ≤ 2× threshold): edge case — `ceil(300/300)=1`, no split fires. Guard: only split when `ceil(est.Lines/maxLines) >= 2`. Correct.

## Risks and Mitigations

| Risk | Likelihood | Mitigation |
|------|-----------|------------|
| Thresholds too aggressive — splits items that are actually fine | Medium | Defaults conservative (300 lines); operators can raise thresholds; stuck panel shows split reason |
| go-git diff fetch adds latency to TriggerTriage hot path | Low | Diff fetch is bounded by repo size; already used in `recentWorkSessionFileLists` with no known latency issues |
| Siblings created then immediately split again (recursive) | Low | Each sibling scoped to ≤ threshold; splitting fires once, siblings start at threshold |
| `CreateBacklogItem` partial failure (some siblings created, some not) | Low-Medium | Log each creation; on failure, do not mark original as stuck — leave original in `idea` for manual retry. This is consistent with other partial-failure handling. |
| Backlog UI shows many siblings from a large split | Low | N capped at 10; existing UI handles multi-item lists |

## Open Questions

1. **Should sibling ACs be a strict partition or a copy of all ACs?** Strict partition is cleaner (each sibling has its own work) but may be confusing if ACs are interdependent. Copy-all is safer but defeats the scope-reduction goal. Plan uses strict partition — revisit if operators find it confusing.
2. **Should the original item auto-archive after split?** The current plan leaves it stuck (like `StuckReasonReworkCap`). An explicit "archive original on split" behavior would reduce clutter but adds complexity. Deferred to operator feedback.
3. **Should splits be tunable per-item** (a `SplitBudgetOverride` field analogous to `ReworkCapOverride`)? Deferred — global config is sufficient for initial rollout.

## Definition of Done

- [ ] All 8 ACs have passing tests
- [ ] `make quick-check` green
- [ ] `make gazelle` produces no diff (Bazel BUILD files in sync)
- [ ] Notification fires in a manual test with an oversized item
- [ ] Config keys documented in `docs/reference/` (or inline in config.go struct comments — same standard as existing config fields)

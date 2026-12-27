# Validation Plan: review-queue-revamp

**Date**: 2026-12-16

## Happy Path Scenario
Given the Baseline in requirements.md (a queue of 12+ idle sessions, legacy layout, terminal opens on click and connects on demand), when the operator, with the three flags on, clicks the first queue row and then steps with `]` (or the Next button) through the queue at 390x844 and at 1280x800, then each next item shows its ask panel and row facts at once, the terminal reaches ready with a `select_ready_*` sample labelled warm or cold (warm p50 < 300 ms, p95 < 1 s on the Story 1.3 harness), the first row and its primary action sit above the fold with top chrome <= 211 px, and with all flags off the page is unchanged.

## Test conventions applied
- Jest (web-app): `cd web-app && bunx jest --no-coverage --testPathPatterns="<pattern>"`; fake timers and an injected clock; `Math.random` pinned wherever jitter exists; no real sleeps; shared fixtures (no copied `jest.mock` preambles, jscpd 0.14% gate); navigation mocked via `@/lib/nav` spreading `jest.requireActual("@/lib/nav/impl.memory")`.
- Go: every new test calls `t.Parallel()` (and subtests); no `t.Setenv`/global state; inject clocks and registries (deterministic-fast-tests); `-v` run counts RUN/PASS lines because a `-run` that matches nothing passes; add one mutation check per new branch (break, see red, restore).
- Playwright e2e (`tests/e2e/`): header `// @feature review-queue:triage`, no `waitForTimeout`, `data-testid`/ARIA locators only, helpers in `tests/e2e/pages/ReviewQueuePage.ts`, spec file names without the word "gate", mobile via `devices[]` (layout only), NO wall-clock latency assertions (latency is judged by the manual harness `scripts/review-queue-latency-check.ts`, never CI).
- Test names: `methodName_should_ExpectedBehavior_When_Condition` (Go: `TestX_should_Y_When_Z`).

## Requirement -> Test Mapping

Requirements are numbered from `requirements.md` (Success Metrics, Scope, Constraints, NFR, Observability, Risk Control):

- REQ-1 Click-anchored select-to-ready client metric, warm vs cold (Observability, Success Metric 1)
- REQ-2 Cut time to first usable terminal: snapshot-first paint (Scope 1, Success Metric 1)
- REQ-3 Bounded prefetch / warm set, bounded concurrency (NFR Performance and Scalability, Rabbit Hole 1)
- REQ-4 Mobile: first row and primary action above the fold, chrome <= 25% of 390x844 (Success Metric 2)
- REQ-5 Rows show decision-critical info: reason, severity, age, ask (Success Metric 3)
- REQ-6 No regression to existing review-queue behavior (Success Metric 4)
- REQ-7 Live-settable flags, layout and prefetch separate, rollback by flipping (Risk Control, Constraints)
- REQ-8 Works on mobile and desktop: touch targets, keyboard, mobile keyboard behavior (Constraints)
- REQ-9 Shared Header not regressed on other routes (Rabbit Hole 4)
- REQ-10 Lazy default tab so triage does not always pay for a terminal (Scope 1, Open Question 4)
- REQ-11 Telemetry is bounded and does not expose session data (Observability, NFR Security)
- REQ-12 Iterative design review rounds with mockups, owner picks recorded (Scope 2)
- REQ-13 Dense layout implemented behind flag with docs/registry/dashboards updated (Scope 3, Observability dashboard)

| Requirement | Test File | Test Name | Type | Scenario |
|---|---|---|---|---|
| REQ-1 | `internal/termlat/termlat_test.go` | `TestNormalizeStage_should_ReturnName_When_SevenSelectReadyStages` | Unit | Happy path |
| REQ-1 | `internal/termlat/termlat_test.go` | `TestNormalizeStage_should_ReturnUnknown_When_SelectReadyBogus` | Unit | Error path |
| REQ-1 | `server/analytics/client_metrics_test.go` | `TestClientMetrics_should_RecordWindowSample_When_SelectReadyColdBeaconIngested` | Integration | Beacon `{select_ready_cold, 295}` lands in the rolling window |
| REQ-1 | `server/analytics/client_metrics_test.go` | `TestClientMetrics_should_RejectStage_When_BrowserSendsEchoServer` | Integration | Browser may not write server stages |
| REQ-1 | `server/analytics/client_metrics_test.go` | `TestClientMetrics_should_CapDuration_When_ValueExceedsMaxTermLatencyMs` | Unit | Error path (cap) |
| REQ-1 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `recorder_should_EmitTotalAndFourStageSplit_When_ColdSelectionCompletes` | Unit | Happy path; split sums to 295 +/- 5 |
| REQ-1 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `recorder_should_DropSample_When_SelectionSupersededBeforePaint` | Unit | Error path |
| REQ-1 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `recorder_should_EmitOnce_When_CompleteCalledTwice` | Unit | Error path (typestate guard) |
| REQ-1 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `warmClass_should_BeSnapshotThenLive_When_SessionRevisitedInPool` | Unit | Revisit never labelled cold |
| REQ-1 | `web-app/src/lib/hooks/__tests__/useSelectTiming.test.tsx` | `useSelectTiming_should_StampBegin_When_ClickStepAutoAdvanceOrDeepLink` | Integration | Hook + page handlers, all five `SelectionOrigin` values |
| REQ-2 | `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` | `TerminalOutput_should_PaintPooledContentAtOnce_When_RevisitAndSnapshotFirstOn` | Unit | Happy path (no loading overlay) |
| REQ-2 | `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` | `TerminalOutput_should_SendNoBytes_When_StaleFrameAwaitingLive` | Unit | Error path (type `y` on `StaleFrame`) |
| REQ-2 | `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` | `TerminalOutput_should_MatchMainLoadingOverlay_When_SnapshotFirstOff` | Unit | Flag-off identity, existing TerminalOutput tests unmodified |
| REQ-2 | `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` | `TerminalOutput_should_NotShowPlaceholder_When_NoCacheEntryExists` | Unit | Cold placeholder only on existing cache entry, no extra RPC |
| REQ-2 | `web-app/src/components/sessions/__tests__/TerminalOutput.snapshotFirst.test.tsx` | `TerminalOutput_should_ReplacePlaceholderWithLive_When_FirstPaintArrives` | Integration | Mocked stream; placeholder -> live, input enabled |
| REQ-2 | `web-app/src/lib/hooks/__tests__/useTerminalSnapshot.redaction.test.ts` | `useTerminalSnapshot_should_RedactTokenPattern_When_PlaceholderRendered` | Unit | Redaction matches the behavior recorded in findings-3.0 |
| REQ-2 | `scripts/review-queue-latency-check.ts` (manual run, Story 1.3/5.5) | `harness_should_WriteP50P95PerStage_When_TwelveSessionClickThrough` | Integration | Manual instance 62871, desktop + 390x844, two runs agree within recorded noise band |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_CapWarmSetAtThree_When_QueueHasThirtyItems` | Unit | Happy path; <= 3 entries, <= 2 concurrent fetches |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_ReleaseEntryAndRecordFailed_When_SnapshotRejects` | Unit | Error path (auth/rate limit/server error, no retry loop) |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_DropItem_When_SessionStoppedArchivedOrDeletedInFlight` | Unit | Error path |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_DiscardSnapshot_When_RequestTokenMismatch` | Unit | Error path (late response never overwrites live or other session) |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_SkipRemoteSession_When_SnapshotSourceUnsupported` | Unit | Error path |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_SendNoBackendResize_When_SessionNotActive` | Unit | Error path |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_KeepEntries_When_ThreeOtherSessionsVisitedAtMaxSizeEight` | Integration | Eviction protection while in `WarmSet`; evicted on exit |
| REQ-3 | `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` | `useReviewQueuePrefetch_should_ComputeWarmTargetOnce_When_AutoAdvanceSettles` | Integration | Settled event after double-advance window; no entry for removed item |
| REQ-3 | `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` | `useReviewQueuePrefetch_should_CancelIntermediate_When_SixStepsWithin500ms` | Unit | Happy path (rapid j/k), outcome `cancelled` |
| REQ-3 | `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` | `useReviewQueuePrefetch_should_SkipPrewarm_When_HiddenSaveDataOrPoolPressure` | Unit | Error path, `table.each` over the three signals |
| REQ-3 | `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` | `useReviewQueuePrefetch_should_MakeNoPrewarmCall_When_FlagOff` | Unit | Flag-off identity |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.visibility.test.tsx` | `pool_should_ResyncOnlyActive_When_VisibilityReturnsWithThreeWarm` | Unit | Happy path (adds `ResizeObserver` mock) |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.visibility.test.tsx` | `pool_should_ForceFullSnapshotResync_When_PromotedAfterHiddenOverThreshold` | Unit | Error/stale path |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.visibility.test.tsx` | `pool_should_SendNoResize_When_IntegerColsRowsUnchanged` | Unit | One-pixel jitter dedupe |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.visibility.test.tsx` | `pool_should_UseLegacyVisibilityPath_When_PrefetchFlagOff` | Integration | Existing `terminal-visibility-resync` tests pass unmodified |
| REQ-3 | `session/streamhub/warmhold_test.go` (conditional Story 3.7) | `TestWarmHold_should_KeepHubBeyondGrace_When_ItemIsQueueHead` | Unit | Happy path (fake clock, `t.Parallel`) |
| REQ-3 | `session/streamhub/warmhold_test.go` (conditional Story 3.7) | `TestWarmHold_should_ReleaseWithinGrace_When_ItemLeavesHead` | Unit | Error path |
| REQ-3 | `session/streamhub/warmhold_test.go` (conditional Story 3.7) | `TestWarmHold_should_RefuseFourth_When_BoundIsThree` | Integration | Hub registry + gauge, bound <= 3 |
| REQ-4 | `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` | `QueueModeFrame_should_OverrideHeaderHeight_When_MobileAndDenseOn` | Unit | Happy path |
| REQ-4 | `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` | `QueueModeFrame_should_LeaveHeaderHeightUnchanged_When_DesktopOrFlagOff` | Unit | Error path |
| REQ-4 | `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` | `pageCss_should_UseViewportHeightVar_When_ModalContentStyled` | Unit | No raw `100dvh` |
| REQ-4 | `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` | `QueueModeFrame_should_SendNoResizeRpc_When_ContainerHeightUnchanged` | Integration | Dense flag toggled via reload, terminal resize count 0 |
| REQ-4 | `tests/e2e/review-queue-dense.spec.ts` | `dense_should_PlaceFirstRowAndApproveAboveFold_When_390x844AndFlagOn` | Integration | Layout only: boundingBox chrome <= 211 px, no timing assertions |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/reviewRowFields.test.ts` | `selectRowFields_should_ReturnReasonSeverityCommandAndWaitingAge_When_ApprovalHigh7m` | Unit | Happy path (HIGH, clamped command, "7m" from `detectedAt`) |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/reviewRowFields.test.ts` | `selectRowFields_should_ShowSeverityNotRecorded_When_RiskLevelEmpty` | Unit | Error path (never Low) |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/reviewRowFields.test.ts` | `selectRowFields_should_FallBackToContext_When_NoAskSnippet` | Unit | Table per reason: approval, question, idle, stuck, task-complete, plan review |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.test.tsx` | `ReviewQueueRow_should_KeepHeight_When_PrStatusArrivesLate` | Unit | Fixed height / no reflow |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.test.tsx` | `ReviewQueueRow_should_RenderPriorityIndicatorOnce_When_Rendered` | Unit | Single badge system |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.test.tsx` | `ReviewQueueRow_should_PreserveTestIdContract_When_DenseOn` | Integration | `review-item-<id>`, `current-item`, `approve-<id>`, `acknowledge-<id>`; approve dispatches the legacy handler |
| REQ-5 | `server/services/<reviewqueue handler>_test.go` (conditional Story 4.2) | `TestListReviewItems_should_PopulateAskSnippet160_When_IdleLastMessageQuestion` | Integration | In-memory repo; membership/priority unchanged vs main |
| REQ-5 | `server/services/<reviewqueue handler>_test.go` (conditional Story 4.2) | `TestListReviewItems_should_RedactToken_When_LastMessageContainsGhpPattern` | Integration | Redaction via `secretscan` in service layer |
| REQ-5 | `server/services/<reviewqueue handler>_test.go` (conditional Story 4.2) | `TestListReviewItems_should_LeaveSnippetEmpty_When_OldClientOrNoAsk` | Unit | Backward compat (additive field) |
| REQ-6 | `web-app/src/components/sessions/__tests__/ReviewQueuePanel.test.tsx` (existing, unmodified) | `existing_suite_should_PassUnmodified_When_DenseFlagOff` | Unit | Regression: legacy markup identical |
| REQ-6 | `web-app/src/app/review-queue/__tests__/ReviewQueue.focus.test.tsx` (existing) | `existing_focus_suite_should_PassUnmodified_When_AnyFlagState` | Unit | Regression |
| REQ-6 | `web-app/src/app/review-queue/__tests__/ReviewQueueContent.auto-advance.test.tsx` (existing) | `existing_autoAdvance_suite_should_PassUnmodified_When_PrefetchOnOrOff` | Integration | Regression; prefetch hook wired into page |
| REQ-6 | `web-app/src/app/review-queue/__tests__/ReviewQueue.ownerAction.test.tsx` (existing) | `existing_ownerAction_suite_should_PassUnmodified_When_DenseOn` | Integration | Regression |
| REQ-6 | `web-app/src/app/review-queue/__tests__/ReviewQueue.history.test.tsx` (conditional Story 4.8) | `ReviewQueue_should_CloseModalOnSingleBack_When_StepNavigationUsesReplace` | Unit | Happy path |
| REQ-6 | `web-app/src/app/review-queue/__tests__/ReviewQueue.history.test.tsx` (conditional Story 4.8) | `ReviewQueue_should_OpenModal_When_DeepLinkSessionParamPresent` | Unit | Error/edge path |
| REQ-6 | `tests/e2e/review-queue-dense.spec.ts` | `legacy_should_RenderLegacyLayoutAndTriage_When_AllFlagsOff` | Integration | Flag-off e2e |
| REQ-6 | `web-app/src/app/review-queue/__tests__/lineBudget.test.ts` (or Story 5.1 `wc -l` check) | `page_should_GrowAtMost60Lines_And_PanelAtMost30_When_Compared` | Unit | Structural budget guard (Story 4.3 AC) |
| REQ-7 | `server/services/flagsvc/feature_flag_specs_test.go` | `TestFeatureFlagSpecs_should_ListThreeReviewQueueFlagsDefaultOff_When_Registered` | Unit | Happy path |
| REQ-7 | `server/services/flagsvc/feature_flag_specs_test.go` | `TestFeatureFlagSpecs_should_RejectDuplicateKey_When_SpecRegisteredTwice` | Unit | Error path |
| REQ-7 | `server/services/flagsvc/feature_flag_specs_test.go` | `TestFeatureFlagService_should_ReturnLiveValue_When_FlagSetViaRpc` | Integration | In-memory store, live-settable, no env var read |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.test.ts` | `resolveReviewQueueFlags_should_ReturnDenseSnapshotAndCap2_When_AllOn` | Unit | Happy path |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.test.ts` | `resolveReviewQueueFlags_should_ReturnLegacyAllFalse_When_FlagRpcUnreachable` | Unit | Error path |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.test.ts` | `resolveReviewQueueFlags_should_CapPrefetchAtOne_When_TerminalWsPoolOff` | Unit | Cap encoded once |
| REQ-7 | `docs/registry` / config-surface tests (`make registry-generate`, `make registry-diff`) | `registry_should_ShowNoDiff_When_SpecsAdded` | Integration | Config-surface + registry gates |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/useRovingRows.test.tsx` | `useRovingRows_should_ExposeSingleTabStop_When_TwentyRows` | Unit | Happy path |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/useRovingRows.test.tsx` | `useRovingRows_should_IgnoreKeys_When_TerminalInputFocusedOrKeyCode229` | Unit | Error path |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/useRovingRows.test.tsx` | `useRovingRows_should_FocusNextRow_When_FocusedRowRemoved` | Unit | Focus never `body`; live region says "Resolved elsewhere" |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/useRovingRows.test.tsx` | `liveRegion_should_UpdateOnce_When_SixStepsWithin500ms` | Unit | Debounce |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.a11y.test.tsx` | `ReviewQueueRow_should_HaveNoAxeViolationsAndAll44pxTargets_When_390Viewport` | Integration | `jest-axe` + size assertion via style stubs |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/QueueDetailHeader.test.tsx` | `QueueDetailHeader_should_Render44pxPrevNext_When_Mobile` | Unit | Happy path |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/QueueDetailHeader.test.tsx` | `SessionDetailView_should_NotFocusTerminal_When_TouchAutoAdvance` | Unit | Error path (no soft keyboard) |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/ReviewQueueRow.a11y.test.tsx` | `rowAnimations_should_NotApply_When_PrefersReducedMotion` | Unit | `matchMedia` stub |
| REQ-9 | `web-app/src/app/review-queue/__tests__/queueModeFrame.test.tsx` | `QueueModeFrame_should_RestoreHeaderHeightVar_When_Unmounted` | Unit | Happy path |
| REQ-9 | `web-app/src/components/layout/__tests__/Header.test.tsx` (existing, unmodified) | `Header_should_RenderIdenticalMarkup_When_DenseFlagOn` | Unit | Error path (Header file not edited) |
| REQ-9 | `tests/e2e/review-queue-dense.spec.ts` | `header_should_KeepHeaderHeightOnOtherRoutes_When_DenseFlagOn` | Integration | `/`, `/rules`, `/triggers` at 390x844 and review-queue at 1280x800 equal main's computed `--header-height` |
| REQ-10 | `web-app/src/components/sessions/__tests__/SessionDetail.defaultTab.test.tsx` | `SessionDetail_should_OpenNoTerminalSocket_When_DefaultTabSummary` | Unit | Happy path |
| REQ-10 | `web-app/src/components/sessions/__tests__/SessionDetail.defaultTab.test.tsx` | `SessionDetail_should_KeepInitialTabTerminal_When_DecisionIsTerminalFirst` | Unit | Error/N-A path (`page.tsx:407` unchanged) |
| REQ-10 | `web-app/src/components/sessions/__tests__/SessionDetail.defaultTab.test.tsx` | `OpenTerminal_should_ConnectAndEmitOneSample_When_TappedFromAskPanel` | Integration | Mocked stream, `origin=click` sample once |
| REQ-11 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `beacon_should_CarryOnlySevenStageNames_When_FiftySelectionsAcrossThirtySessions` | Unit | Happy path; no session id anywhere |
| REQ-11 | `web-app/src/lib/telemetry/__tests__/selectToReady.test.ts` | `beacon_should_KeepOriginRendererWsPoolInConsoleOnly_When_Flushed` | Unit | Error path (no extra labels) |
| REQ-11 | `internal/termlat/termlat_test.go` | `TestLabels_should_MatchMainLabelNames_When_SevenStagesAdded` | Integration | Prometheus registration: label names identical, stage set = main + 7 |
| REQ-11 | `web-app/src/lib/hooks/__tests__/useReviewQueuePrefetch.test.tsx` | `debugHook_should_ExposeWarmSetCountersOnWindowOnly_When_Prefetching` | Unit | Counters not Prometheus series |
| REQ-12 | `project_plans/review-queue-revamp/design/mockups/r1-structure/` | `r1_should_ProduceTwoVariantsBothViewports_When_RoundComplete` | Unit | Manual artifact check (files exist, chrome <= 211 px in V1) |
| REQ-12 | `project_plans/review-queue-revamp/design/mockups/r{1..4}/decision.md` | `decision_should_RecordPickOrProvisionalDefault_When_ThreeDaysElapse` | Unit | Stop rule (owner non-response) |
| REQ-12 | `design/mockups/r4-final/*.html` | `finalMockup_should_ReportZeroAxeAaViolations_When_AxeRunOnStaticHtml` | Integration | `bunx @axe-core/cli` or playwright-axe against local file |
| REQ-12 | `design/measurements.md` | `measurements_should_RecordChromeBudgetFromRealBrowser_When_0_1_3InlineCards` | Integration | Manual instance, real rendering (not CSS-derived) |
| REQ-13 | `docs` registry/docs-coverage (`make registry-diff`, `make docs-coverage`) | `registry_should_ShowNoPendingChanges_When_NewComponentsCarryFeatureMarkers` | Integration | `// +feature:` markers in first 10 lines |
| REQ-13 | `web-app` gates (`bun run lint:duplicates`, bundle report, `make lint`) | `gates_should_PassDuplicationBundleAndLint_When_BranchMergedWithMain` | Integration | <= 0.14% dup, initial JS <= 1 KB growth, zero-warning lint |
| REQ-13 | dashboard JSON (Task 5.4a) | `dashboard_should_RenderSelectReadyP50P95ByStage_When_SamplesExist` | Integration | PromQL verified against live VictoriaMetrics output |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/QueueStrip.test.tsx` | `QueueStrip_should_ShowCountOldestAgeAndFilterBadge_When_ItemsPresent` | Unit | Happy path |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/QueueStrip.test.tsx` | `QueueStrip_should_ShowSingleStatusSlotByPriority_When_OfflineAndStaleBoth` | Unit | Error path (offline > stale > new) |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/LaneChip.test.tsx` | `LaneChip_should_FilterListAndAnnounce_When_Tapped` | Unit | Happy path |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/LaneChip.test.tsx` | `LaneChip_should_ShowAllClearWithShowAllExit_When_ActiveLaneEmpty` | Unit | Error path |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.matrix.test.ts` | `flagMatrix_should_BlockInputOnStaleTerminal_When_AnyOfEightFlagCombinations` | Unit | Iterates all 8 combinations; prewarmed or placeholder-painted Terminal sends no bytes until live attach (Story 5.1c) |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.matrix.test.ts` | `flagMatrix_should_EqualMain_When_AllOff` | Integration | All-off DOM snapshot equals main; existing suites unmodified |
| REQ-7 | `web-app/src/lib/features/__tests__/reviewQueueFlags.test.ts` | `resolveReviewQueueFlags_should_ForcePrefetchCapZero_When_SnapshotFirstOff` | Unit | Error path: prefetch on, snapshot_first off gives cap 0 |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_RejectInput_When_PrewarmedEntryDockedBeforeLiveAttach` | Unit | Entry-level read-only guard independent of flags |
| REQ-3 | `web-app/src/lib/terminal/__tests__/TerminalPool.prewarm.test.tsx` | `prewarm_should_KeepSessionIdOnContainer_When_TwoPrewarmsResolveInterleaved` | Unit | Error path: `data-session-id` matches content; no cross-session write (pre-mortem #7) |
| REQ-2 | `project_plans/review-queue-revamp/implementation/findings-1.3-baseline.md` (Task 3.Ga) | `gate_should_ReturnNoGo_When_PredictedWarmP50Above300OrGhosttyNotSharingPool` | Unit | Manual computation check: cold 420, mount 60, create 40 gives 320 ms, NO-GO; verdict and re-ordered wave recorded |
| REQ-1 | `scripts/review-queue-latency-check.ts` (manual) | `harness_should_ReachSixtySamplesPerCellWithinCvBound_When_BaselineRun` | Integration | N >= 60 per cell, CV <= 25% across two runs, raw JSON stored |
| REQ-10 | `web-app/src/components/sessions/queue/__tests__/AskPanel.test.tsx` | `AskPanel_should_PaintFromRowData_When_DefaultTabTerminalAndTerminalConnecting` | Unit | Story 4.9: first frame, independent of `DefaultTab` |
| REQ-10 | `web-app/src/components/sessions/queue/__tests__/AskPanel.test.tsx` | `AskPanel_should_RunLegacyApproveHandlerOnce_When_ApproveTapped` | Integration | In-place action |
| REQ-10 | `web-app/src/components/sessions/queue/__tests__/AskPanel.test.tsx` | `AskPanel_should_ShowTerminalUnavailableRetryAndKeepActionsEnabled_When_StreamBlocked` | Unit | Error path (UX-20) |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/QueueFilterSheet.test.tsx` | `QueueFilterSheet_should_ShowBadgeAndClearAll_When_TwoFiltersApplied` | Unit | Task 4.3f (UX-14); Escape returns focus to the button |
| REQ-13 | `web-app/src/components/sessions/queue/__tests__/useQueueStatusSlot.test.ts` | `useQueueStatusSlot_should_PreferOfflineOverStaleOverNew_When_AllTrue` | Unit | Task 4.3g (UX-15/16/27) |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/queueFeedback.test.ts` | `feedback_should_DisableApproveDenyWithNeedsConnection_When_Offline` | Unit | Task 4.5d; also Already handled / inline Retry / Resolved elsewhere copy |
| REQ-5 | `web-app/src/components/sessions/queue/__tests__/useSkipUndo.test.ts` | `useSkipUndo_should_OfferUndoFiveSecondsAndConfirmSkipAllCount_When_Used` | Unit | Task 4.5e (UX-13), fake timers; "Can't undo: already resolved" path |
| REQ-6 | `web-app/src/components/sessions/queue/__tests__/buildQueueSequence.test.ts` | `buildQueueSequence_should_IncludeOwnerActionAndPlanReviewInOrder_When_Stepping` | Unit | Task 4.6e (UX-6); existing auto-advance tests unmodified |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/QueueShortcutHelp.test.tsx` | `help_should_ListFinalKeyMapAndCloseBeforeDetail_When_QuestionMarkThenEscape` | Unit | Task 4.6f (UX-28); a/d/s/z inactive while terminal focused |
| REQ-8 | `web-app/src/components/sessions/queue/__tests__/QueueActionTray.test.tsx` | `QueueActionTray_should_KeepSendVisibleAndSeparateApproveDeny_When_KeyboardOpenMobile` | Unit | Task 4.7d (UX-3/12/36) |

## UX Acceptance Tests

One test per criterion UX-1 .. UX-39 in `design/ux.md` section 5. Playwright specs live in `tests/e2e/review-queue-dense.spec.ts` (layout/behavior, no timing) and `tests/e2e/review-queue-edge-states.spec.ts`; page helper `tests/e2e/pages/ReviewQueuePage.ts`. "Manual" rows run on a manual instance (62871), never `:8543`.

| UX Criterion | Test File | Test Name | Tool | Steps |
|---|---|---|---|---|
| UX-1 chrome <= 211 px, first row + action above fold | review-queue-dense.spec.ts | `chrome_should_BeAtMost211px_When_390x844With20Items` | Playwright | Flag on, 20 seeded items; boundingBox of strip+chips+slot; first row and Approve in viewport |
| UX-2 >= 5 rows, each >= 44 px | review-queue-dense.spec.ts | `rows_should_ShowFiveAt44px_When_390x844` | Playwright | Count rows with bottom <= 844; assert height >= 44 |
| UX-3 approve in <= 2 taps / 1 key | review-queue-dense.spec.ts | `approve_should_TakeTwoTapsOrOneKey_When_ApprovalRowSelected` | Playwright | Mobile: tap row, tap Approve; desktop: focus row, press approve key |
| UX-4 answer in <= 3 taps with ask visible | review-queue-dense.spec.ts | `answer_should_TakeThreeTaps_When_QuestionWithOptions` | Playwright | Tap row, choose option, Send; assert ask text visible without terminal tab |
| UX-5 next item ask panel immediate, terminal ready via N1 | review-queue-dense.spec.ts + manual harness | `next_should_ShowAskPanelAtOnce_And_EmitSelectReady_When_Stepped` | Playwright (no timing) + Manual (harness p50 < 300 ms, p95 < 1 s) | Step with `]`; ask panel testid visible in first frame; `window.__ssqQueueDebug` shows one sample; latency read from harness JSON |
| UX-6 owner-action/plan-review in same sequence | review-queue-dense.spec.ts | `sequence_should_IncludeOwnerActionAndPlanReview_When_Stepping` | Playwright | Step j through all items; types appear in order; non-actable button reads "Open in backlog" |
| UX-7 count + oldest age in strip | review-queue-dense.spec.ts | `strip_should_ShowCountAndOldestAge_When_PageLoaded` | Playwright | Assert strip text without opening anything |
| UX-8 row shows reason, ask, age, severity text+icon | ReviewQueueRow.test.tsx (jest) + Playwright | `row_should_ShowReasonAskAgeSeverity_When_Rendered` | Jest + Playwright | Each reason type fixture; assert text and icon role |
| UX-9 "Severity not recorded" | ReviewQueueRow.test.tsx | `row_should_ShowSeverityNotRecorded_When_RiskLevelEmpty` | Jest | Item with empty `risk_level`; never "Low" |
| UX-10 path/program/branch/tags in detail in one tap | review-queue-dense.spec.ts | `detail_should_ExposeMetadata_When_OneTapAndRowOmitsIt` | Playwright | Row lacks metadata; open detail, metadata visible |
| UX-11 swipe has tap equivalent | review-queue-dense.spec.ts | `swipe_should_HaveTapEquivalent_When_SwipeEnabled` | Playwright | Each swipe action has visible button producing same result |
| UX-12 approve/deny not adjacent-equal-size | review-queue-dense.spec.ts | `approveDeny_should_BeSeparatedOrConfirmed_When_Mobile` | Playwright | Gap >= 8 px or confirm step per R3; single tap on edge cannot trigger both |
| UX-13 Skip undo >= 5 s; Skip all confirm with count | review-queue-dense.spec.ts | `skip_should_OfferUndo5s_And_SkipAllConfirmCount_When_Used` | Playwright (fake clock via `page.clock`) | Skip, undo visible; Skip all shows "N items" confirm |
| UX-14 filters in one sheet with count badge, Clear all | review-queue-dense.spec.ts | `filters_should_LiveInOneSheetWithBadgeAndClearAll_When_Applied` | Playwright | Open sheet, set 2 filters, badge "2", Clear all resets |
| UX-15 offline disables approve/deny | review-queue-edge-states.spec.ts | `offline_should_DisableApproveDenyWithNeedsConnection_When_NetworkDown` | Playwright | `context.setOffline(true)`; strip "Offline"; Retry present; list browsable |
| UX-16 stale age + Retry | review-queue-edge-states.spec.ts | `stale_should_ShowDataAgeAndRetry_When_RefreshFails` | Playwright | Route-fail refresh; strip "Showing data from Nm ago" |
| UX-17 resolved elsewhere toast + advance + focus | review-queue-edge-states.spec.ts | `resolvedElsewhere_should_ToastAdvanceAndFocusNextRow_When_SelectedVanishes` | Playwright | Resolve via API while selected; toast, next item, focus on next row, Undo/recent link |
| UX-18 "Already handled" | review-queue-edge-states.spec.ts | `action_should_ShowAlreadyHandledNoErrorStyle_When_ItemAlreadyResolved` | Playwright | Stub 409/not-found; row removed |
| UX-19 inline failure + Retry | review-queue-edge-states.spec.ts | `action_should_ShowInlineRetry_When_RpcFails` | Playwright | Route-fail approve; row remains actionable |
| UX-20 terminal connecting/failed, ask usable | review-queue-edge-states.spec.ts | `terminal_should_ShowConnectingThenUnavailableRetry_And_AskUsable_When_StreamFails` | Playwright | Block WS; actions still clickable |
| UX-21 empty "All clear" with working count | review-queue-edge-states.spec.ts | `empty_should_ShowAllClearWorkingCountAndExit_When_NoItems` | Playwright | Empty seed; "Show working" chip |
| UX-22 first-load failure | review-queue-edge-states.spec.ts | `firstLoad_should_ShowErrorRetryAndSessionsLink_When_ListFails` | Playwright | Route-fail list RPC |
| UX-23 every banner/toast/sheet/modal has exit | review-queue-edge-states.spec.ts | `overlays_should_CloseViaKeyboardAndTouch_When_Open` | Playwright | Escape and close button for each overlay |
| UX-24 focus to next row + live region | useRovingRows.test.tsx (jest) + Playwright | `focus_should_MoveToNextRowAndAnnounce_When_ItemLeaves` | Jest + Playwright | Approve; activeElement is next row; live region text |
| UX-25 close returns focus and scroll | review-queue-dense.spec.ts | `close_should_RestoreFocusAndScroll_When_DetailClosed` | Playwright | Scroll list, open row 12, close; same row focused, scrollTop equal |
| UX-26 single Back leaves page if replace chosen | ReviewQueue.history.test.tsx + Playwright | `back_should_LeaveQueue_When_StepsUseReplace` | Jest + Playwright | Open A, step B, C, `goBack` once (conditional on R3) |
| UX-27 new items never reorder under cursor | review-queue-dense.spec.ts | `newItems_should_WaitBehindSlot_When_ListUpdates` | Playwright | Inject new item; order unchanged until slot tapped |
| UX-28 shortcuts inactive in input/terminal; help lists final map | useRovingRows.test.tsx + Playwright | `shortcuts_should_BeInactive_When_TerminalFocused_And_HelpListsMap` | Jest + Playwright | Type `j` in terminal; `?` opens help, compare to R4 map |
| UX-29 full keyboard operability | review-queue-dense.spec.ts | `flow_should_BeKeyboardOperable_When_DesktopOnly` | Playwright | Tab through strip, chips, sheet, list, detail, dismiss |
| UX-30 role=list, row names, no nested interactive | ReviewQueueRow.a11y.test.tsx | `list_should_ExposeRoleListAndRowNames_When_Rendered` | Jest (jest-axe) | Accessible name "Approval needed, high severity, 14 minutes, title" |
| UX-31 contrast 4.5:1 / 3:1 both themes | review-queue-dense.spec.ts | `contrast_should_MeetAA_When_LightAndDark` | Playwright + axe | Axe color-contrast per theme; non-text via manual check of focus ring |
| UX-32 reflow at 320 px and 200% text | review-queue-dense.spec.ts | `layout_should_ReflowNoHorizontalScroll_When_320pxAnd200PercentText` | Playwright | `scrollWidth <= clientWidth` except the chip row |
| UX-33 reduced motion | ReviewQueueRow.a11y.test.tsx + Playwright | `motion_should_BeInstant_When_PrefersReducedMotion` | Jest + Playwright (`reducedMotion: 'reduce'`) | No animation classes; no shimmer |
| UX-34 N of M announced once per settled selection | useRovingRows.test.tsx | `liveRegion_should_AnnounceOnce_When_SettledAfterRapidStepping` | Jest (fake timers) | Six steps in 500 ms, one update |
| UX-35 axe zero AA on final mockup | design/mockups/r4-final | `finalMockup_should_ReportZeroAxeAaViolations_When_AxeRun` | Playwright + axe on static HTML | Run axe on desktop and mobile HTML |
| UX-36 keyboard open keeps Send + ask visible; safe area | manual | `keyboard_should_KeepSendVisible_When_AnsweringQuestionOnPhone` | Manual (device, Story 5.3) | Open question, raise soft keyboard; Send and ask visible; no home-indicator overlap |
| UX-37 real-phone confirm of UX-1, 2, 11, 36 | `design/device-checklist.md` | `phone_should_PassUx1Ux2Ux11Ux36_When_RunOnIosAndAndroid` | Manual (owner + device) | Execute checklist items; record pass/fail + screenshot |
| UX-38 flags off = current behavior, no rebuild | review-queue-dense.spec.ts + jest | `flagsOff_should_MatchLegacyAndExistingSuitesPass_When_Reloaded` | Playwright + Jest | Flip each flag off in Settings -> Features, reload; legacy DOM and unmodified existing tests |
| UX-39 Header unchanged on other routes >= 900 px | review-queue-dense.spec.ts | `header_should_NotChange_When_DenseFlagOnAt900pxPlus` | Playwright | Computed `--header-height` equals main at `/`, `/rules`, `/triggers`, review-queue at 1280x800 |

## Test Stack
- **Unit**: Jest + React Testing Library + `jest-axe` (web-app, Bun runner `bunx jest`); Go `testing` + testify with `t.Parallel()` for `internal/termlat`, `server/analytics`, `server/services/flagsvc`, `session/streamhub`.
- **Integration**: Jest with mocked stream/transport and shared fixtures; Go with in-memory ent repo (`NewTestEntRepository`) and injected clocks; harness `scripts/review-queue-latency-check.ts` (Bun + Playwright, manual, never CI, no assertions).
- **E2E / UX**: Playwright against the per-worker isolated server (`global-setup.ts`), `baseUrl()` helper, layout/behavior only; manual checklist for latency numbers and real-device behavior.

## Coverage Targets and How to Measure

| Stack | Coverage command | Target |
|---|---|---|
| Go | `go test ./internal/termlat/... ./server/analytics/... ./server/services/flagsvc/... ./session/streamhub/... -race -coverprofile=coverage.out && go tool cover -func=coverage.out` (use `-v` and count RUN/PASS lines) | >= 80% line on changed packages |
| TypeScript/Jest | `cd web-app && bunx jest --coverage --coverageThreshold='{"global":{"lines":80}}' --testPathPatterns="review-queue\|queue/\|TerminalPool\|selectToReady\|reviewQueueFlags"` | >= 80% line on new files |
| Duplication | `cd web-app && bun run lint:duplicates` | <= 0.14% |
| E2E | `cd tests/e2e && bun run test review-queue-dense.spec.ts review-queue-edge-states.spec.ts` | all pass, flag on and off |

- All public service methods: happy path + error paths covered (Go stage normalization, whitelist, flag specs, conditional AskSnippet).
- All external integrations (flag RPC, snapshot RPC, beacon): unit mocked + at least one integration test (listed above).
- UX acceptance criteria: each of UX-1..UX-39 has a test or manual step.
- Mutation check per new branch (Go and jest): break the branch, confirm a named test fails, restore.
- Migration test: N/A. No schema or data migration. Story 4.2 adds an additive optional proto field; backward compatibility is covered by `TestListReviewItems_should_LeaveSnippetEmpty_When_OldClientOrNoAsk` (conditional).

## Gaps and notes
- Latency targets (p50 < 300 ms, p95 < 1 s) are validated only by the manual harness, by repo rule (no wall-clock assertions in CI); the Playwright rows assert layout/state only.
- Conditional stories (3.4x, 3.7, 4.2, 4.8) have tests listed but run only if triggered; 3.4x has no tests because its ACs are written in its own ADR. Story 4.8 is optional polish. Story 3.G (go/no-go) is a computed manual verdict, not an automated test.
- R3-dependent rows (UX-11, UX-12, UX-26, `DefaultTab`) will be finalized after the owner picks; names may change, criteria will not.
- Path caveat: some `Test File` paths (reviewqueue handler for 4.2, hook locations) are named from plan.md Files lists or marked as placeholders and must be confirmed against actual paths at implementation.

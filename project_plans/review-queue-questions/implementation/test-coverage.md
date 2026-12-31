# Coverage of the plan's Tests section

Checked on 2026-12-31 against main (`1bc125d44`) and [PR #2321](https://github.com/tstapler/stapler-squad/pull/2321), which was open with failing checks: rows citing it count only once it merges. `..._KeepTheStoredAsk_When_TheFlagIsRolledBack` and `NeedsYou.a11y.test.tsx` are added with this change. No case has a browser end-to-end test yet, because no page renders the "Needs you" components (plan task F).

| Case | State | Tests, or why not |
|---|---|---|
| Concurrent double submit | Store on main; RPC in #2321 | `TestAnswerAsk_should_ApplyOnce_When_SubmittedConcurrently`, `TestSubmitAsk_should_ApplyOnce_When_SubmittedTwiceAtOnce` |
| Effect refused on a stale target | #2321 | `TestSubmitAsk_should_RefuseTheEffect_When_TargetWentStale`, `..._RefuseDisposition_When_ItemStatusChanged` |
| Crash between answer and effect | #2321, with a known defect | `TestFinishPendingAskEffects_should_*`. At head `f8ca1908`, `!interrupted \|\| true` in `ask_effects.go` disables resuming an interrupted retry |
| Legacy path, inline buttons, panel against a new row | On main | `TestAnswerGuidanceRequest_should_NotApply_When_RowIsABatchedAsk`, `TestBuildDescriptors_should_OfferOnlyOpen_When_TheRowIsABatchedAsk`, `GuidanceRequestPanel.test.tsx`, `NotificationItem.guidance.test.tsx` |
| Coalescing and cap with mixed rows | On main | `TestGuidanceStore_should_KeepLegacyAndAskRowsApart_When_TextMatches`, `..._NotCountAskRows_When_CappingLegacyRows`, `TestCreateAsk_should_Succeed_When_LegacyRowsAreAtCap` |
| Each flag stage and rollback | On main; answering after rollback in #2321 | `TestAskOwner_ShouldBeOffByDefaultAndRequireStages`, `TestAskOwner_should_FollowFlagStages`, `..._KeepTheStoredAsk_When_TheFlagIsRolledBack`, `TestSubmitAsk_should_RefuseEffects_When_TheEffectsStageIsOff` |
| Old rows in "Needs you" | Components only | `NeedsYou.test.tsx`, `model.test.ts`. The page does not mount them yet (task F) |
| The redirect | **Not covered** | `/owner-inbox` has no redirect yet (task G) |
| Push and Slack text | On main | `TestGuidanceCreatedNotifier_should_*`, `TestNotifyGuidance_should_PostOneLinePerPrompt`, `TestBuildInlineNotification_should_LinkTheReviewQueue_When_AskIsBatched` |
| Phone viewport, keyboard open over the sticky footer | **Not covered** | Needs the mounted page (task F). jsdom has no layout; Playwright emulation also has no real keyboard, so check on a device too |
| Accessibility | Components only | `NeedsYou.a11y.test.tsx` (axe, both layouts). Contrast and page landmarks need the Playwright axe run on the mounted page (task F) |

Still to write once tasks C, F and G are on main: an e2e spec that seeds an ask, submits it from `/review-queue?ask=<id>` with a signed-in session, checks the per-answer results, the `/owner-inbox` redirect, a phone viewport and axe.

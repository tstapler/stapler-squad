# Coverage of the plan's Tests section

Checked on 2026-12-31 against main (`2b2dee8c9`). The browser end-to-end case is [`tests/e2e/ask-owner.spec.ts`](../../../tests/e2e/ask-owner.spec.ts): one Submit from `/review-queue?ask=<id>` with per-answer results and an applied waiver, a browser that is not signed in, the `/owner-inbox` redirect and hidden navigation entry, a 390px viewport and an axe scan of the cards.

| Case | State | Tests, or why not |
|---|---|---|
| Concurrent double submit | Store and RPC | `TestAnswerAsk_should_ApplyOnce_When_SubmittedConcurrently`, `TestSubmitAsk_should_ApplyOnce_When_SubmittedTwiceAtOnce` |
| Effect refused on a stale target | On main | `TestSubmitAsk_should_RefuseTheEffect_When_TargetWentStale`, `..._RefuseDisposition_When_ItemStatusChanged` |
| Crash between answer and effect | On main | `TestFinishPendingAskEffects_should_*`, including resuming an interrupted retry |
| Legacy path, inline buttons, panel against a new row | On main | `TestAnswerGuidanceRequest_should_NotApply_When_RowIsABatchedAsk`, `TestBuildDescriptors_should_OfferOnlyOpen_When_TheRowIsABatchedAsk`, `GuidanceRequestPanel.test.tsx`, `NotificationItem.guidance.test.tsx` |
| Coalescing and cap with mixed rows | On main | `TestGuidanceStore_should_KeepLegacyAndAskRowsApart_When_TextMatches`, `..._NotCountAskRows_When_CappingLegacyRows`, `TestCreateAsk_should_Succeed_When_LegacyRowsAreAtCap` |
| Each flag stage and rollback | On main | `TestAskOwner_ShouldBeOffByDefaultAndRequireStages`, `TestAskOwner_should_FollowFlagStages`, `..._KeepTheStoredAsk_When_TheFlagIsRolledBack`, `TestSubmitAsk_should_RefuseEffects_When_TheEffectsStageIsOff` |
| Old rows in "Needs you" | Components and page | `NeedsYou.test.tsx`, `model.test.ts`, `ReviewQueue.needsYou.test.tsx` |
| The redirect | Page and browser | `OwnerInboxPage.test.tsx` (flag on redirects, off unchanged), `useNavPageFilter.test.ts`, `ask-owner.spec.ts` |
| Push and Slack text | On main | `TestGuidanceCreatedNotifier_should_*`, `TestNotifyGuidance_should_PostOneLinePerPrompt`, `TestBuildInlineNotification_should_LinkTheReviewQueue_When_AskIsBatched` |
| Phone viewport, keyboard open over the sticky footer | Viewport only | `ask-owner.spec.ts` checks reflow at 390px; Playwright emulation has no real keyboard, so check on a device |
| Accessibility | Components and mounted cards | `NeedsYou.a11y.test.tsx` (axe, both layouts); `ask-owner.spec.ts` runs axe, with contrast, on the cards. Page landmarks are not scanned |

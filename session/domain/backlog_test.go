package domain

import (
	"errors"
	"testing"
)

// TestStuckReason_IsValid_should_returnTrueForKnown_And_FalseForUnknown verifies
// that all six StuckReason constants validate as true, and an arbitrary unknown
// string validates as false — the validated-at-boundary guard that keeps
// unvalidated strings from ever reaching MarkStuck.
func TestStuckReason_IsValid_should_returnTrueForKnown_And_FalseForUnknown(t *testing.T) {
	t.Parallel()
	for _, r := range AllStuckReasons {
		if !r.IsValid() {
			t.Errorf("StuckReason(%q).IsValid() = false, want true", r)
		}
	}

	if StuckReason("banana").IsValid() {
		t.Errorf(`StuckReason("banana").IsValid() = true, want false`)
	}
}

// TestRequestScope_IsValid_should_ReturnTrue_When_ValueIsBacklogItem confirms
// the known RequestScope constants validate as true before ever reaching the
// database (CreateGuidanceRequest's fail-fast validation).
func TestRequestScope_IsValid_should_ReturnTrue_When_ValueIsBacklogItem(t *testing.T) {
	t.Parallel()
	for _, s := range []RequestScope{RequestScopeBacklogItem, RequestScopeSession, RequestScopeStandalone} {
		if !s.IsValid() {
			t.Errorf("RequestScope(%q).IsValid() = false, want true", s)
		}
	}
}

// TestRequestScope_IsValid_should_ReturnFalse_When_ValueIsUnknown confirms an
// arbitrary unknown scope string is rejected.
func TestRequestScope_IsValid_should_ReturnFalse_When_ValueIsUnknown(t *testing.T) {
	t.Parallel()
	if RequestScope("carrier-pigeon").IsValid() {
		t.Errorf(`RequestScope("carrier-pigeon").IsValid() = true, want false`)
	}
}

// TestQuestionType_IsValid_should_ReturnTrue_When_ValueIsKnown mirrors
// RequestScope's coverage for the sibling QuestionType enum.
func TestQuestionType_IsValid_should_ReturnTrue_When_ValueIsKnown(t *testing.T) {
	t.Parallel()
	for _, qt := range []QuestionType{QuestionTypeYesNo, QuestionTypeMultipleChoice, QuestionTypeShortAnswer} {
		if !qt.IsValid() {
			t.Errorf("QuestionType(%q).IsValid() = false, want true", qt)
		}
	}
}

// TestQuestionType_IsValid_should_ReturnFalse_When_ValueIsUnknown confirms an
// arbitrary unknown question type string is rejected.
func TestQuestionType_IsValid_should_ReturnFalse_When_ValueIsUnknown(t *testing.T) {
	t.Parallel()
	if QuestionType("essay").IsValid() {
		t.Errorf(`QuestionType("essay").IsValid() = true, want false`)
	}
}

// TestStuckReasonReworkBlockedStale_should_beValid_When_Checked confirms the
// new reason (review-gate-stale-session-rework) round-trips through IsValid
// exactly like the other 11 established reasons.
func TestStuckReasonReworkBlockedStale_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonReworkBlockedStale.IsValid() {
		t.Errorf("StuckReasonReworkBlockedStale.IsValid() = false, want true")
	}
}

// TestAllStuckReasons_should_contain32Entries_When_Enumerated is a regression
// guard: catches an accidental removal from AllStuckReasons (which would
// silently exclude a valid reason from every consumer that iterates the full
// set, e.g. exhaustiveness tests) independent of IsValid's own switch. Bumped
// from 20 to 21 by session-worktree-reconciliation's StuckReasonWorktreeInconsistent
// addition (Architecture-A2), to 22 by cross-host-claim-dedup's
// StuckReasonBlockedByClaim, to 23 by StuckReasonRepeatedNoopDispatch, to 24 by
// StuckReasonMergedPRUnverified, to 25 by StuckReasonVerdictUndelivered, to 26 by StuckReasonTransitionDenied, to 27 by StuckReasonOversizedScope, to 30 by the three epic-dispatch reasons, to 31 by StuckReasonPRLandedHeld, and to 32 by StuckReasonRepeatedLoop.
func TestAllStuckReasons_should_contain32Entries_When_Enumerated(t *testing.T) {
	t.Parallel()
	if len(AllStuckReasons) != 32 {
		t.Errorf("len(AllStuckReasons) = %d, want 32", len(AllStuckReasons))
	}
}

func TestStuckReasonBlockedByClaim_should_beValidAndListed_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonBlockedByClaim.IsValid() {
		t.Errorf("StuckReasonBlockedByClaim.IsValid() = false, want true")
	}
	found := false
	for _, r := range AllStuckReasons {
		found = found || r == StuckReasonBlockedByClaim
	}
	if !found {
		t.Errorf("StuckReasonBlockedByClaim missing from AllStuckReasons")
	}
}

// TestStuckReasonSteerFailed_should_beValid_When_Checked confirms the new
// reason (pr-fix-steering Epic 4.3, ADR-002) round-trips through IsValid
// exactly like the other established reasons.
func TestStuckReasonSteerFailed_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonSteerFailed.IsValid() {
		t.Errorf("StuckReasonSteerFailed.IsValid() = false, want true")
	}
}

// TestStuckReasonPRNeedsFix_should_beValid_When_Checked confirms the new
// reason (ReconcilePRPending's missing backoff gate fix,
// docs/tasks/backlog-feature-improvement.md 2026-07-28) round-trips through
// IsValid exactly like the other 12 established reasons.
func TestStuckReasonPRNeedsFix_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonPRNeedsFix.IsValid() {
		t.Errorf("StuckReasonPRNeedsFix.IsValid() = false, want true")
	}
}

// TestStuckReasonLikelyFlaky_should_beValid_When_Checked confirms the new
// Story 3.2.1 reason round-trips through IsValid like every other established
// reason.
func TestStuckReasonLikelyFlaky_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonLikelyFlaky.IsValid() {
		t.Errorf("StuckReasonLikelyFlaky.IsValid() = false, want true")
	}
}

// TestStuckReasonRespawnBlockedActive_should_beValid_When_Checked confirms
// the new reason (AutoRespawnAutonomousWork/AutoReopenForPRFix/
// AutoRespawnReview's audit-trail fix) round-trips through IsValid exactly
// like the other established reasons.
func TestStuckReasonRespawnBlockedActive_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonRespawnBlockedActive.IsValid() {
		t.Errorf("StuckReasonRespawnBlockedActive.IsValid() = false, want true")
	}
}

// TestStuckReasonMultipleReasons_should_beValid_When_Checked confirms the new
// synthetic, aggregate reason (backlog-bounce-escalation, Epic 1.1) round-trips
// through IsValid exactly like the other established reasons.
func TestStuckReasonMultipleReasons_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonMultipleReasons.IsValid() {
		t.Errorf("StuckReasonMultipleReasons.IsValid() = false, want true")
	}
}

// TestStuckReasonBounceCapExhausted_should_beValid_When_Checked confirms the
// new synthetic, aggregate reason (backlog-bounce-escalation, Epic 1.1)
// round-trips through IsValid exactly like the other established reasons.
func TestStuckReasonBounceCapExhausted_should_beValid_When_Checked(t *testing.T) {
	t.Parallel()
	if !StuckReasonBounceCapExhausted.IsValid() {
		t.Errorf("StuckReasonBounceCapExhausted.IsValid() = false, want true")
	}
}

// TestBacklogCategory_IsValid_should_ReturnTrue_When_KnownOrEmpty verifies all
// 4 category constants validate as true, AND (unlike StuckReason above) the
// empty string also validates as true — "uncategorized" is a legitimate value
// here, not an unvalidated placeholder.
func TestBacklogCategory_IsValid_should_ReturnTrue_When_KnownOrEmpty(t *testing.T) {
	t.Parallel()
	known := []BacklogCategory{
		BacklogCategoryBugfix, BacklogCategoryFeature, BacklogCategoryChore, BacklogCategoryRefactor, "",
	}
	for _, c := range known {
		if !c.IsValid() {
			t.Errorf("BacklogCategory(%q).IsValid() = false, want true", c)
		}
	}
}

// TestBacklogCategory_IsValid_should_ReturnFalse_When_Unknown guards against
// an unvalidated string ever being treated as a real category.
func TestBacklogCategory_IsValid_should_ReturnFalse_When_Unknown(t *testing.T) {
	t.Parallel()
	if BacklogCategory("banana").IsValid() {
		t.Errorf(`BacklogCategory("banana").IsValid() = true, want false`)
	}
}

// TestTransitionGuard_should_BlockDequeue_When_ItemHasUnresolvedBlockers
// covers the ready/queued->in_progress guard's HasUnresolvedBlockers branch:
// an item gated on a still-unresolved blocker must never be allowed to
// dequeue/start, regardless of its plan-approval state, and a resolved (or
// absent) blocker must not itself block the transition.
func TestTransitionGuard_should_BlockDequeue_When_ItemHasUnresolvedBlockers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		from    BacklogStatus
		blocked bool
		wantErr error
	}{
		{
			name:    "ready to in_progress blocked by unresolved blocker",
			from:    BacklogStatusReady,
			blocked: true,
			wantErr: ErrUnresolvedBlockers,
		},
		{
			name:    "queued to in_progress blocked by unresolved blocker",
			from:    BacklogStatusQueued,
			blocked: true,
			wantErr: ErrUnresolvedBlockers,
		},
		{
			name:    "ready to in_progress allowed once blockers resolved",
			from:    BacklogStatusReady,
			blocked: false,
			wantErr: nil,
		},
		{
			name:    "queued to in_progress allowed with no blockers at all",
			from:    BacklogStatusQueued,
			blocked: false,
			wantErr: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := BacklogItemTransitionInput{
				Status:                tc.from,
				HasUnresolvedBlockers: tc.blocked,
				SkipPlanning:          true, // isolate the blocker guard from the plan guard
			}
			err := TransitionGuard(item, BacklogStatusInProgress)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("TransitionGuard(%+v, in_progress) = %v, want %v", item, err, tc.wantErr)
			}
		})
	}
}

// TestTransitionGuard_should_RejectQueuedToInProgress_When_PlanArtifactsPathIsStale
// is the defense-in-depth half of the fix for backlog item
// 1cfae441-8953-41e6-803d-959062119d4f: even once TriggerTriage only ever
// persists a plan_artifacts_path that existed at the time triage completed
// (the primary fix, in server/services/backlogsvc/triage/trigger_triage.go), a
// path that was valid then can still be deleted later — e.g. its triage
// worktree reaped by CleanupTerminalItem after the item went terminal and was
// then reopened. This package does no I/O itself (see its doc comment), so
// TransitionGuard trusts the caller-supplied PlanArtifactsPathMissing bool
// rather than os.Stat-ing PlanArtifactsPath directly — mirroring how
// HasUnresolvedBlockers above is also computed by the caller, not here.
func TestTransitionGuard_should_RejectQueuedToInProgress_When_PlanArtifactsPathIsStale(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		from    BacklogStatus
		missing bool
		wantErr error
	}{
		{
			name:    "ready to in_progress blocked by stale plan path",
			from:    BacklogStatusReady,
			missing: true,
			wantErr: ErrPlanArtifactsMissing,
		},
		{
			name:    "queued to in_progress blocked by stale plan path",
			from:    BacklogStatusQueued,
			missing: true,
			wantErr: ErrPlanArtifactsMissing,
		},
		{
			name:    "queued to in_progress allowed when plan path still exists",
			from:    BacklogStatusQueued,
			missing: false,
			wantErr: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := BacklogItemTransitionInput{
				Status:                   tc.from,
				PlanApproved:             true,
				PlanArtifactsPath:        "/some/path/that/once/existed",
				PlanArtifactsPathMissing: tc.missing,
			}
			err := TransitionGuard(item, BacklogStatusInProgress)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("TransitionGuard(%+v, in_progress) = %v, want %v", item, err, tc.wantErr)
			}
		})
	}
}

func TestFormatOwnerActionWaiver_should_ShowOneBasedNumbers(t *testing.T) {
	t.Parallel()
	if got := FormatOwnerActionWaiver(0, 2); got != "[waive criterion 1, 3] " {
		t.Fatalf("FormatOwnerActionWaiver(0, 2) = %q", got)
	}
	// A row raised before the change carries the 0-based "AC" marker.
	legacy, ok := ParseOwnerActionWaiver(OwnerActionQuestionPrefix + "[waive AC 0] x")
	if !ok || len(legacy) != 1 || legacy[0] != 0 {
		t.Fatalf("legacy marker = %v, %v; want [0], true", legacy, ok)
	}
}

func TestParseOwnerActionWaiver_should_RoundTripOnlyMarkedOwnerActionQuestions(t *testing.T) {
	t.Parallel()
	q := OwnerActionQuestionPrefix + FormatOwnerActionWaiver(4) + "AC4 hostage to unrelated flake"
	idx, ok := ParseOwnerActionWaiver(q)
	if !ok || len(idx) != 1 || idx[0] != 4 {
		t.Fatalf("ParseOwnerActionWaiver(%q) = %v, %v; want [4], true", q, idx, ok)
	}

	multi, ok := ParseOwnerActionWaiver(OwnerActionQuestionPrefix + FormatOwnerActionWaiver(0, 2) + "x")
	if !ok || len(multi) != 2 || multi[0] != 0 || multi[1] != 2 {
		t.Fatalf("multi-criterion marker = %v, %v; want [0 2], true", multi, ok)
	}

	for name, text := range map[string]string{
		"zero number":     OwnerActionQuestionPrefix + "[waive criterion 0] y",
		"no prefix":       FormatOwnerActionWaiver(4) + "x",
		"no marker":       OwnerActionQuestionPrefix + "plain question",
		"marker mid-text": OwnerActionQuestionPrefix + "see [waive AC 4] later",
		"non-numeric":     OwnerActionQuestionPrefix + "[waive AC x] y",
	} {
		if _, ok := ParseOwnerActionWaiver(text); ok {
			t.Errorf("%s: parsed %q as a waiver", name, text)
		}
	}
}

func TestCriterionVerdict_should_NeedOwner_Only_When_NotPassAndUnfixableOrWaiverProposed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		v    CriterionVerdict
		want bool
	}{
		{"fail default class", CriterionVerdict{Outcome: ReviewOutcomeFail}, false},
		{"fail not done", CriterionVerdict{Outcome: ReviewOutcomeFail, FailureClass: FailureClassNotDone}, false},
		{"fail unattainable", CriterionVerdict{Outcome: ReviewOutcomeFail, FailureClass: FailureClassUnattainable}, true},
		{"unverifiable environmental", CriterionVerdict{Outcome: ReviewOutcomeUnverifiable, FailureClass: FailureClassEnvironmental}, true},
		{"partial with proposed waiver", CriterionVerdict{Outcome: ReviewOutcomePartial, ProposedWaiver: true}, true},
		{"pass ignores class", CriterionVerdict{Outcome: ReviewOutcomePass, FailureClass: FailureClassUnattainable, ProposedWaiver: true}, false},
	}
	for _, c := range cases {
		if got := c.v.NeedsOwner(); got != c.want {
			t.Errorf("%s: NeedsOwner() = %v, want %v", c.name, got, c.want)
		}
	}
	if FailureClass("BOGUS").IsValid() || !FailureClass("").IsValid() {
		t.Error("IsValid must accept empty and reject unknown classes")
	}
}

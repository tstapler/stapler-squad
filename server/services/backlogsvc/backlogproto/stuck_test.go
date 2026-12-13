package backlogproto

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// Every mapped reason's enum name is "STUCK_REASON_" + the upper-cased domain string.
func TestToProtoStuckReason(t *testing.T) {
	t.Parallel()
	for _, r := range []domain.StuckReason{
		domain.StuckReasonPRReadyUnmerged, domain.StuckReasonReworkCap, domain.StuckReasonAbandonedReview,
		domain.StuckReasonStaleWork, domain.StuckReasonBouncing, domain.StuckReasonPushFailed,
		domain.StuckReasonOrphanedTriage, domain.StuckReasonAutonomousStuck, domain.StuckReasonSpawnFailed,
		domain.StuckReasonPlanNotApproved, domain.StuckReasonPRPendingNoPR, domain.StuckReasonReworkBlockedStale,
		domain.StuckReasonPRNeedsFix, domain.StuckReasonRespawnBlockedActive, domain.StuckReasonLikelyFlaky,
		domain.StuckReasonBlockedByDependency, domain.StuckReasonMultipleReasons, domain.StuckReasonBounceCapExhausted,
		domain.StuckReasonSteerFailed, domain.StuckReasonBlockedByClaim, domain.StuckReasonWorktreeInconsistent,
		domain.StuckReasonRepeatedNoopDispatch, domain.StuckReasonMergedPRUnverified,
		domain.StuckReasonVerdictUndelivered, domain.StuckReasonTransitionDenied,
	} {
		assert.Equal(t, "STUCK_REASON_"+strings.ToUpper(string(r)), ToProtoStuckReason(r).String())
	}
	assert.Equal(t, sessionv1.StuckReason_STUCK_REASON_UNSPECIFIED, ToProtoStuckReason("nope"))
}

func TestStuckBacklogItemToProto(t *testing.T) {
	t.Parallel()
	row := backlogdto.OpenStuckStateData{
		ItemID: "i", ItemTitle: "title", ItemStatus: "review", Reason: domain.StuckReasonStaleWork,
		FirstDetectedAt: t1, LastCheckedAt: t2, PrNumber: 4, PrURL: "http://pr", Context: "ctx",
		RemediationAttempts: 2, DiagnoseNudgeCount: 3, PlanArtifactsPath: "/plan", NextRemediationAt: &t3,
	}
	want := &sessionv1.StuckBacklogItem{
		ItemId: "i", Title: "title", Status: "review", Reason: sessionv1.StuckReason_STUCK_REASON_STALE_WORK,
		FirstDetectedAt: ts(t1), LastCheckedAt: ts(t2), PrNumber: 4, PrUrl: "http://pr", Context: "ctx",
		RemediationAttempts: 2, DiagnoseNudgeCount: 3, PlanArtifactsPath: "/plan", NextRemediationAt: ts(t3),
	}
	assertProtoEqual(t, want, StuckBacklogItemToProto(row))

	denial := domain.TransitionDenial{Caller: "c", From: "review", To: "done", Reason: "r"}
	row.Reason, row.Context = domain.StuckReasonTransitionDenied, domain.FormatTransitionDeniedContext(denial, "detail")
	got := StuckBacklogItemToProto(row)
	assert.Equal(t, []string{"c", "review", "done", "r"}, []string{got.DeniedCaller, got.DeniedFrom, got.DeniedTo, got.DeniedReason})

	row.Reason = domain.StuckReasonStaleWork
	assert.Empty(t, StuckBacklogItemToProto(row).DeniedCaller, "denial fields only for transition_denied rows")
}

package backlogproto

import (
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ToProtoStuckReason maps a domain.StuckReason to its proto enum value. An
// unknown/invalid reason string maps to STUCK_REASON_UNSPECIFIED rather than
// panicking. MarkStuck only ever writes validated compile-time constants, but
// this mapping stays defensive against any row a future migration or direct
// DB write could introduce.
//
//nolint:gocyclo // one case per enum value; moved unchanged from backlogsvc
func ToProtoStuckReason(reason domain.StuckReason) sessionv1.StuckReason {
	switch reason {
	case domain.StuckReasonPRReadyUnmerged:
		return sessionv1.StuckReason_STUCK_REASON_PR_READY_UNMERGED
	case domain.StuckReasonReworkCap:
		return sessionv1.StuckReason_STUCK_REASON_REWORK_CAP
	case domain.StuckReasonAbandonedReview:
		return sessionv1.StuckReason_STUCK_REASON_ABANDONED_REVIEW
	case domain.StuckReasonStaleWork:
		return sessionv1.StuckReason_STUCK_REASON_STALE_WORK
	case domain.StuckReasonBouncing:
		return sessionv1.StuckReason_STUCK_REASON_BOUNCING
	case domain.StuckReasonPushFailed:
		return sessionv1.StuckReason_STUCK_REASON_PUSH_FAILED
	case domain.StuckReasonOrphanedTriage:
		return sessionv1.StuckReason_STUCK_REASON_ORPHANED_TRIAGE
	case domain.StuckReasonAutonomousStuck:
		return sessionv1.StuckReason_STUCK_REASON_AUTONOMOUS_STUCK
	case domain.StuckReasonSpawnFailed:
		return sessionv1.StuckReason_STUCK_REASON_SPAWN_FAILED
	case domain.StuckReasonPlanNotApproved:
		return sessionv1.StuckReason_STUCK_REASON_PLAN_NOT_APPROVED
	case domain.StuckReasonPRPendingNoPR:
		return sessionv1.StuckReason_STUCK_REASON_PR_PENDING_NO_PR
	case domain.StuckReasonReworkBlockedStale:
		return sessionv1.StuckReason_STUCK_REASON_REWORK_BLOCKED_STALE
	case domain.StuckReasonPRNeedsFix:
		return sessionv1.StuckReason_STUCK_REASON_PR_NEEDS_FIX
	case domain.StuckReasonRespawnBlockedActive:
		return sessionv1.StuckReason_STUCK_REASON_RESPAWN_BLOCKED_ACTIVE
	case domain.StuckReasonLikelyFlaky:
		return sessionv1.StuckReason_STUCK_REASON_LIKELY_FLAKY
	case domain.StuckReasonBlockedByDependency:
		return sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_DEPENDENCY
	case domain.StuckReasonMultipleReasons:
		return sessionv1.StuckReason_STUCK_REASON_MULTIPLE_REASONS
	case domain.StuckReasonBounceCapExhausted:
		return sessionv1.StuckReason_STUCK_REASON_BOUNCE_CAP_EXHAUSTED
	case domain.StuckReasonSteerFailed:
		return sessionv1.StuckReason_STUCK_REASON_STEER_FAILED
	case domain.StuckReasonBlockedByClaim:
		return sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_CLAIM
	case domain.StuckReasonWorktreeInconsistent:
		return sessionv1.StuckReason_STUCK_REASON_WORKTREE_INCONSISTENT
	case domain.StuckReasonRepeatedNoopDispatch:
		return sessionv1.StuckReason_STUCK_REASON_REPEATED_NOOP_DISPATCH
	case domain.StuckReasonMergedPRUnverified:
		return sessionv1.StuckReason_STUCK_REASON_MERGED_PR_UNVERIFIED
	case domain.StuckReasonVerdictUndelivered:
		return sessionv1.StuckReason_STUCK_REASON_VERDICT_UNDELIVERED
	case domain.StuckReasonTransitionDenied:
		return sessionv1.StuckReason_STUCK_REASON_TRANSITION_DENIED
	case domain.StuckReasonOversizedScope:
		return sessionv1.StuckReason_STUCK_REASON_OVERSIZED_SCOPE
	case domain.StuckReasonBlockedByEpicCap:
		return sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_CAP
	case domain.StuckReasonBlockedByFileOverlap:
		return sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_FILE_OVERLAP
	case domain.StuckReasonBlockedByEpicEscalation:
		return sessionv1.StuckReason_STUCK_REASON_BLOCKED_BY_EPIC_ESCALATION
	case domain.StuckReasonPRLandedHeld:
		return sessionv1.StuckReason_STUCK_REASON_PR_LANDED_HELD
	case domain.StuckReasonRepeatedLoop:
		return sessionv1.StuckReason_STUCK_REASON_REPEATED_LOOP
	default:
		return sessionv1.StuckReason_STUCK_REASON_UNSPECIFIED
	}
}

// StuckBacklogItemToProto maps an OpenStuckStateData projection (already
// filtered to open + un-snoozed by FindOpenStuckStates) to its proto
// representation. allow_auto_merge is left unset here; ListStuckBacklogItems populates it via
// populateAutoMerge so one lookup serves every item of a repo.
func StuckBacklogItemToProto(row backlogdto.OpenStuckStateData) *sessionv1.StuckBacklogItem {
	item := &sessionv1.StuckBacklogItem{
		ItemId:          row.ItemID,
		Title:           row.ItemTitle,
		Status:          string(row.ItemStatus),
		Reason:          ToProtoStuckReason(row.Reason),
		FirstDetectedAt: timestamppb.New(row.FirstDetectedAt),
		LastCheckedAt:   timestamppb.New(row.LastCheckedAt),
		// #nosec G115 -- pr_number is a GitHub PR number: the production write path
		// (backlog_service_lifecycle.go) stores it from a *int32 RPC field, and the
		// only other writer is the e2e-only debug seed handler (never registered
		// outside STAPLER_SQUAD_INSTANCE=e2e-local); either way it's a real GitHub
		// PR number, structurally bounded well under int32 range.
		PrNumber:            int32(row.PrNumber),
		PrUrl:               row.PrURL,
		Context:             row.Context,
		RemediationAttempts: row.RemediationAttempts,
		DiagnoseNudgeCount:  row.DiagnoseNudgeCount,
		PlanArtifactsPath:   row.PlanArtifactsPath,
	}
	if row.NextRemediationAt != nil {
		item.NextRemediationAt = timestamppb.New(*row.NextRemediationAt)
	}
	if row.Reason == domain.StuckReasonTransitionDenied {
		if d, ok := domain.ParseTransitionDeniedContext(row.Context); ok {
			item.DeniedCaller, item.DeniedFrom, item.DeniedTo, item.DeniedReason = d.Caller, d.From, d.To, d.Reason
		}
	}
	return item
}

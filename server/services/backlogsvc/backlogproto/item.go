package backlogproto

import (
	"encoding/json"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/backlog/stuck"
	"github.com/tstapler/stapler-squad/session/backlogstore"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// AcCriteriaToProto converts criteria (used for the waivers an update dropped) to proto form.
func AcCriteriaToProto(cs []domain.AcCriterion) []*sessionv1.AcCriterion {
	out := make([]*sessionv1.AcCriterion, len(cs))
	for i, c := range cs {
		out[i] = &sessionv1.AcCriterion{
			// #nosec G115 -- index into one item's short AC list.
			Index: int32(c.Index), Text: c.Text, Status: string(c.Status),
			WaiverReason: c.WaiverReason, WaivedBy: c.WaivedBy, WaivedAt: c.WaivedAt,
		}
	}
	return out
}

// ItemSessionToProto converts an ItemSessionSummary to its proto representation.
// costFor, if non-nil, is called with the tmux session UUID to populate EstimatedCostUsd.
func ItemSessionToProto(is backlogdto.ItemSessionSummary, costFor func(tmuxUUID string) float64) *sessionv1.ItemSession {
	p := &sessionv1.ItemSession{
		Id:          is.ID,
		SessionUuid: is.SessionUUID,
		SessionRole: is.Role,
		// #nosec G115 -- git commit count for a single session's worktree, bounded
		// by realistic repo activity during one session's lifetime.
		CommitCountSinceSpawn:    int32(is.CommitCountSinceSpawn),
		LastCommitMessage:        is.LastCommitMessage,
		CreatedAt:                timestamppb.New(is.CreatedAt),
		PipelineModeSnapshot:     is.PipelineModeSnapshot,
		PipelineModeSnapshotHash: is.PipelineModeSnapshotHash,
		ResolvedProgram:          is.ResolvedProgram,
		ResolvedModel:            is.ResolvedModel,
		ExecutorSnapshotHash:     is.ExecutorSnapshotHash,
		ConfiguredProgram:        is.ConfiguredProgram,
		ExecutorFallbackReason:   is.ExecutorFallbackReason,
		CostPriced:               is.CostPriced,
		EndReason:                is.EndReason,
		FailureCapturePath:       is.FailureCapturePath,
		ErrorDetail:              is.ErrorDetail,
		ClaimantHostId:           is.ClaimantHostID,
		BaseCommitSha:            is.BaseCommitSha,
	}
	if is.StartedAt != nil {
		p.StartedAt = timestamppb.New(*is.StartedAt)
	}
	if is.EndedAt != nil {
		p.EndedAt = timestamppb.New(*is.EndedAt)
	}
	if is.LastCommitAt != nil {
		p.LastCommitAt = timestamppb.New(*is.LastCommitAt)
	}
	if is.LastFileTouchAt != nil {
		p.LastFileTouchAt = timestamppb.New(*is.LastFileTouchAt)
	}
	// Populate the review verdict when it was eagerly loaded.
	if rv := is.ReviewVerdict; rv != nil {
		p.ReviewVerdict = &sessionv1.ReviewVerdict{
			Id:             rv.ID,
			OverallOutcome: rv.OverallOutcome,
			Summary:        rv.Summary,
			// #nosec G115 -- token count for one review's diff, bounded by realistic
			// diff/LLM-context sizes, nowhere near int32 range.
			DiffTokenCount: int32(rv.DiffTokenCount),
			DiffTruncated:  rv.DiffTruncated,
			OverrideBy:     rv.OverrideBy,
			OverrideReason: rv.OverrideReason,
			CreatedAt:      timestamppb.New(rv.CreatedAt),
		}
		if rv.OverrideAt != nil {
			p.ReviewVerdict.OverrideAt = timestamppb.New(*rv.OverrideAt)
		}
		// Deserialize per-criterion verdicts from JSON storage.
		if rv.PerCriterion != "" {
			var cvs []domain.CriterionVerdict
			if jsonErr := json.Unmarshal([]byte(rv.PerCriterion), &cvs); jsonErr == nil {
				p.ReviewVerdict.PerCriterion = make([]*sessionv1.CriterionVerdict, len(cvs))
				for i, cv := range cvs {
					p.ReviewVerdict.PerCriterion[i] = &sessionv1.CriterionVerdict{
						// #nosec G115 -- index into one backlog item's acceptance-criteria
						// list, bounded by realistic AC list length (a handful of entries).
						CriterionIndex: int32(cv.CriterionIndex),
						Outcome:        string(cv.Outcome),
						Evidence:       cv.Evidence,
						FailureClass:   string(cv.FailureClass),
						ProposedWaiver: cv.ProposedWaiver,
					}
				}
			}
		}
	}
	// Populate triage result when stored as JSON in ItemSession.TriageResult.
	if is.TriageResult != "" {
		var tr triageResultJSON
		if jsonErr := json.Unmarshal([]byte(is.TriageResult), &tr); jsonErr != nil {
			log.WarningLog().Printf("[itemSessionToProto] invalid triage_result JSON for session %s: %v", is.ID, jsonErr)
		} else {
			suggs := make([]*sessionv1.TriageSuggestion, len(tr.Suggestions))
			for i, sg := range tr.Suggestions {
				suggs[i] = &sessionv1.TriageSuggestion{Text: sg.Text, Rationale: sg.Rationale}
			}
			tasks := make([]*sessionv1.TriageTask, len(tr.Tasks))
			for i, t := range tr.Tasks {
				tasks[i] = &sessionv1.TriageTask{Text: t.Text, Estimate: t.Estimate, Category: t.Category}
			}
			// ClarifyingQuestions: MCP-submitted results store them as a top-level field.
			// Headless triage embeds questions as suggestions with rationale="question".
			// Derive from both sources so both paths populate the proto field correctly.
			clarifying := tr.ClarifyingQuestions
			for _, sg := range tr.Suggestions {
				if sg.Rationale == "question" {
					clarifying = append(clarifying, sg.Text)
				}
			}
			p.TriageResult = &sessionv1.TriageResult{
				Summary:             tr.Summary,
				Suggestions:         suggs,
				ClarifyingQuestions: clarifying,
				Tasks:               tasks,
				// #nosec G115 -- triage rework iteration counter, bounded by the small
				// configurable rework cap (config.MaxAutoReworkIterationsOrDefault, default 5).
				Iteration: int32(tr.Iteration),
				Feedback:  tr.Feedback,
			}
		}
	}
	if dr, ok := backlogstore.ParseDiagnoseResult(is.DiagnoseResult); ok {
		p.DiagnoseResult = &sessionv1.DiagnoseResult{
			Outcome: dr.Outcome, Summary: dr.Summary, FiledItemId: dr.FiledItemID,
			DiagnosedAt: timestamppb.New(dr.DiagnosedAt),
		}
	}
	if costFor != nil && is.SessionUUID != "" {
		p.EstimatedCostUsd = costFor(is.SessionUUID)
	}
	// Fall back to the persisted cost for headless sessions where live lookup returns 0.
	if p.EstimatedCostUsd == 0 && is.EstimatedCostUsd > 0 {
		p.EstimatedCostUsd = is.EstimatedCostUsd
	}
	return p
}

// triageResultJSON is the JSON shape stored by submit_triage_result and read back
// by ItemSessionToProto. Uses canonical session.TriageSuggestion / session.TriageTask
// to keep the schema in sync across the MCP tool, headless path, and proto conversion.
type triageResultJSON struct {
	Summary             string                      `json:"summary"`
	Suggestions         []pipeline.TriageSuggestion `json:"suggestions"`
	ClarifyingQuestions []string                    `json:"clarifying_questions,omitempty"`
	Tasks               []pipeline.TriageTask       `json:"tasks,omitempty"`
	Iteration           int                         `json:"iteration,omitempty"`
	Feedback            string                      `json:"feedback,omitempty"`
}

// BacklogItemSummaryToProto maps a BacklogItemSummary to the proto BacklogItem message.
// Used by ListBacklogItems to avoid over-hydrating description/plan fields.
// engine must be the caller's s.engine (see allowedTransitionStrings); no
// per-item StageConfigSnapshot fallback is passed here — unlike
// BacklogItemToProto, BacklogItemSummary doesn't carry StatusEvents (that's
// the whole point of the "summary" — avoid over-hydration), so
// BuildStageConfigSnapshotFallback has nothing to reconstruct from.
func BacklogItemSummaryToProto(item *backlogdto.BacklogItemSummary, engine domain.WorkflowEngine, costFor func(tmuxUUID string) float64) *sessionv1.BacklogItem {
	p := &sessionv1.BacklogItem{
		Id:                 item.ID,
		PublicId:           item.PublicIDRaw,
		IsIntegrationChild: item.IsIntegrationChild,
		IntegrationChildId: item.IntegrationChildID,
		ItemType:           item.ItemType,
		ItemSubtype:        item.ItemSubtype,
		ParentId:           item.ParentID,
		PlanVersion:        int32(item.PlanVersion), // #nosec G115 -- bounded by epicplan.MaxPlanVersion
		NeedsSplit:         item.NeedsSplit,
		Title:              item.Title,
		// #nosec G115 -- ent schema enforces priority in [1,5] (field.Int("priority").Min(1).Max(5))
		Priority:   int32(item.Priority),
		Status:     string(item.Status),
		RepoPath:   item.RepoPath,
		Notes:      item.Notes,
		ExternalId: item.ExternalID,
		Labels:     item.Labels,
		PrUrl:      item.PrURL,
		// #nosec G115 -- pr_number is a GitHub PR number; production writers store it
		// from a *int32 RPC field, structurally bounded well under int32 range.
		PrNumber:           int32(item.PrNumber),
		CreatedAt:          timestamppb.New(item.CreatedAt),
		UpdatedAt:          timestamppb.New(item.UpdatedAt),
		AllowedTransitions: allowedTransitionStrings(engine, item.Status, nil),
		// Plan-gating fields: board/list-view cards derive their primary
		// action (getAvailableActions in itemActions.ts) from
		// SkipPlanning/PlanApproved/PlanArtifactsPath directly, so this
		// "lightweight" summary must carry them too, not just GetBacklogItem's
		// full BacklogItemToProto — omitting them here silently zero-valued
		// PlanArtifactsPath for any item whose data reached the client via
		// ListBacklogItems (or a WatchBacklogItems reconnect resync, which
		// shares this same conversion), flipping a ready item with an
		// approved-pending plan to show "Trigger Triage" instead of "Approve
		// Plan". Same class of gap as AllowedTransitions (#585).
		SkipPlanning:        item.SkipPlanning,
		PlanApproved:        item.PlanApproved,
		PlanArtifactsPath:   item.PlanArtifactsPath,
		PlanRejectionReason: item.PlanRejectionReason,
	}
	p.PluginId = item.SourcePluginID
	p.HasPendingGuidanceRequests = item.HasPendingGuidanceRequests
	if item.ExternalURL != "" {
		p.ExternalUrl = &item.ExternalURL
	}
	if item.ArchivedAt != nil {
		p.ArchivedAt = timestamppb.New(*item.ArchivedAt)
	}
	if item.AcceptanceCriteria != "" {
		criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
		if err == nil {
			protoAC := make([]*sessionv1.AcCriterion, len(criteria))
			for i, c := range criteria {
				protoAC[i] = &sessionv1.AcCriterion{
					// #nosec G115 -- index into one backlog item's acceptance-criteria
					// list, bounded by realistic AC list length (a handful of entries).
					Index:  int32(c.Index),
					Text:   c.Text,
					Status: string(c.Status),

					WaiverReason: c.WaiverReason,
					WaivedBy:     c.WaivedBy,
					WaivedAt:     c.WaivedAt,
				}
			}
			p.AcceptanceCriteria = protoAC
		}
	}
	if len(item.ItemSessions) > 0 {
		protoSessions := make([]*sessionv1.ItemSession, len(item.ItemSessions))
		var totalCost float64
		for i, is := range item.ItemSessions {
			ps := ItemSessionToProto(is, costFor)
			protoSessions[i] = ps
			totalCost += ps.EstimatedCostUsd
		}
		p.ItemSessions = protoSessions
		p.TotalEstimatedCostUsd = totalCost
	}
	return p
}

// allowedTransitionStrings returns the string form of
// engine.AllowedTransitions(from, fallback), for BacklogItem.allowed_transitions.
// engine must be the caller's real, request-scoped s.engine (not a hardcoded
// DefaultWorkflowEngine) so a CUSTOM-stage item gets its actual configured
// transitions rather than an empty slice (#585) — see the docstrings on
// BacklogItemToProto/BacklogItemSummaryToProto below for how fallback is
// derived per caller.
func allowedTransitionStrings(engine domain.WorkflowEngine, from domain.BacklogStatus, fallback *domain.StageConfigSnapshot) []string {
	targets := engine.AllowedTransitions(from, fallback)
	out := make([]string, len(targets))
	for i, t := range targets {
		out[i] = string(t)
	}
	return out
}

// BacklogItemToProto maps a BacklogItemData to the proto BacklogItem message.
// engine must be the caller's s.engine — see allowedTransitionStrings.
func BacklogItemToProto(item *backlogdto.BacklogItemData, engine domain.WorkflowEngine, costFor func(tmuxUUID string) float64) *sessionv1.BacklogItem {
	p := &sessionv1.BacklogItem{
		WorkflowSuggestions:  workflowSuggestionsToProto(backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions)),
		Id:                   item.ID,
		IsIntegrationChild:   item.IsIntegrationChild,
		IntegrationChildId:   item.IntegrationChildID,
		ItemType:             item.ItemType,
		ItemSubtype:          item.ItemSubtype,
		ParentId:             item.ParentID,
		DiscoveredFromItemId: item.DiscoveredFromItemID,
		FileBoundaries:       item.FileBoundaries,
		PlanVersion:          int32(item.PlanVersion), // #nosec G115 -- bounded by epicplan.MaxPlanVersion
		PlanLog:              item.PlanLog,
		NeedsSplit:           item.NeedsSplit,
		EpicConcurrencyCap:   int32(item.EpicConcurrencyCap), // #nosec G115 -- clamped to epicplan.MaxConcurrencyCap
		EpicBudgetTokens:     item.EpicBudgetTokens,
		TokenBudgetUsed:      item.TokenBudgetUsed,
		Title:                item.Title,
		Description:          item.Description,
		// #nosec G115 -- ent schema enforces priority in [1,5] (field.Int("priority").Min(1).Max(5))
		Priority:            int32(item.Priority),
		Status:              item.Status,
		RepoPath:            item.RepoPath,
		SkipReviewGate:      item.SkipReviewGate,
		SkipPlanning:        item.SkipPlanning,
		AutoSpawnSession:    item.AutoSpawnSession,
		AutoCreatePr:        item.AutoCreatePR,
		AutoApprovePlan:     item.AutoApprovePlan,
		PipelineMode:        &item.PipelineMode,
		Category:            &item.Category,
		PlanApproved:        item.PlanApproved,
		PlanArtifactsPath:   item.PlanArtifactsPath,
		PlanRejectionReason: item.PlanRejectionReason,
		Notes:               item.Notes,
		ExternalId:          item.ExternalID,
		Labels:              item.Labels,
		SourceId:            item.SourceID,
		PrUrl:               item.PrURL,
		// #nosec G115 -- pr_number is a GitHub PR number; production writers store it
		// from a *int32 RPC field, structurally bounded well under int32 range.
		PrNumber:           int32(item.PrNumber),
		CreatedAt:          timestamppb.New(item.CreatedAt),
		UpdatedAt:          timestamppb.New(item.UpdatedAt),
		AllowedTransitions: allowedTransitionStrings(engine, domain.BacklogStatus(item.Status), backlogdto.BuildStageConfigSnapshotFallback(item)),
		DuplicateRef:       duplicateRefPending(item),
		DuplicatePending:   duplicateRefPending(item) != "",
		PublicId:           item.PublicIDRaw,
	}
	p.PluginId = item.SourcePluginID
	p.HasPendingGuidanceRequests = item.HasPendingGuidanceRequests
	if item.ExternalURL != "" {
		p.ExternalUrl = &item.ExternalURL
	}
	p.ClaimingHostId = item.ClaimingHostID
	if item.BaseBranch != "" {
		p.BaseBranch = &item.BaseBranch
	}
	if item.PlanApprovedAt != nil {
		p.PlanApprovedAt = timestamppb.New(*item.PlanApprovedAt)
	}
	if item.PlanRejectedAt != nil {
		p.PlanRejectedAt = timestamppb.New(*item.PlanRejectedAt)
	}
	if item.ArchivedAt != nil {
		p.ArchivedAt = timestamppb.New(*item.ArchivedAt)
	}
	if item.ReworkCapOverride != nil {
		// #nosec G115 -- rework_cap_override is only ever set from a *int32 RPC field
		// (backlog_service_lifecycle.go's int(*req.Msg.ReworkCapOverride)), so this
		// int -> int32 round trip cannot lose information.
		override := int32(*item.ReworkCapOverride)
		p.ReworkCapOverride = &override
	}
	if item.CostBudgetThresholdUsd != nil {
		threshold := *item.CostBudgetThresholdUsd
		p.CostBudgetThresholdUsd = &threshold
	}

	// Parse acceptance criteria JSON into repeated AcCriterion.
	if item.AcceptanceCriteria != "" {
		criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
		if err == nil {
			protoAC := make([]*sessionv1.AcCriterion, len(criteria))
			for i, c := range criteria {
				protoAC[i] = &sessionv1.AcCriterion{
					// #nosec G115 -- index into one backlog item's acceptance-criteria
					// list, bounded by realistic AC list length (a handful of entries).
					Index:  int32(c.Index),
					Text:   c.Text,
					Status: string(c.Status),

					WaiverReason: c.WaiverReason,
					WaivedBy:     c.WaivedBy,
					WaivedAt:     c.WaivedAt,
				}
			}
			p.AcceptanceCriteria = protoAC
		}
	}

	// Populate item sessions when they were eagerly loaded.
	if len(item.ItemSessions) > 0 {
		protoSessions := make([]*sessionv1.ItemSession, len(item.ItemSessions))
		var totalCost float64
		for i, is := range item.ItemSessions {
			ps := ItemSessionToProto(is, costFor)
			protoSessions[i] = ps
			totalCost += ps.EstimatedCostUsd
		}
		p.ItemSessions = protoSessions
		p.TotalEstimatedCostUsd = totalCost
	}

	// Populate status events when they were eagerly loaded.
	if len(item.StatusEvents) > 0 {
		protoEvents := make([]*sessionv1.BacklogStatusEvent, len(item.StatusEvents))
		for i, ev := range item.StatusEvents {
			protoEvents[i] = &sessionv1.BacklogStatusEvent{
				Id:                         ev.ID,
				FromStatus:                 ev.FromStatus,
				ToStatus:                   ev.ToStatus,
				TriggeredBy:                ev.TriggeredBy,
				CreatedAt:                  timestamppb.New(ev.CreatedAt),
				Note:                       ev.Note,
				StageNameSnapshot:          ev.StageNameSnapshot,
				AllowedTransitionsSnapshot: ev.AllowedTransitionsSnapshot,
			}
		}
		p.StatusEvents = protoEvents
	}

	// Populate progress notes (the implementer's report_progress audit trail)
	// when they were eagerly loaded.
	if len(item.ProgressNotes) > 0 {
		protoNotes := make([]*sessionv1.BacklogProgressNote, len(item.ProgressNotes))
		for i, n := range item.ProgressNotes {
			protoNotes[i] = &sessionv1.BacklogProgressNote{
				Id: n.ID,
				// #nosec G115 -- index into one backlog item's acceptance-criteria
				// list, bounded by realistic AC list length (a handful of entries).
				CriterionIndex: int32(n.CriterionIndex),
				Note:           n.Note,
				Status:         n.Status,
				CreatedAt:      timestamppb.New(n.CreatedAt),
			}
		}
		p.ProgressNotes = protoNotes
	}

	// Populate activity notes (the ungated post_backlog_update log) when they
	// were eagerly loaded.
	if len(item.ActivityNotes) > 0 {
		protoActivityNotes := make([]*sessionv1.BacklogActivityNote, len(item.ActivityNotes))
		for i := range item.ActivityNotes {
			protoActivityNotes[i] = ActivityNoteDataToProto(&item.ActivityNotes[i])
		}
		p.ActivityNotes = protoActivityNotes
	}

	return p
}

// ItemSourceToProto maps an ItemSourceData to the proto ItemSource message.
func ItemSourceToProto(src *backlogdto.ItemSourceData) *sessionv1.ItemSource {
	p := &sessionv1.ItemSource{
		Id:                    src.ID,
		PluginId:              src.PluginID,
		DisplayName:           src.DisplayName,
		Enabled:               src.Enabled,
		ForwardSyncEnabled:    src.ForwardSyncEnabled,
		BackwardSyncEnabled:   src.BackwardSyncEnabled,
		ForwardSyncCloseLabel: src.ForwardSyncCloseLabel,
		TokenConfigured:       src.TokenConfigured,
		CreatedAt:             timestamppb.New(src.CreatedAt),
		UpdatedAt:             timestamppb.New(src.UpdatedAt),
	}
	if src.LastSyncedAt != nil {
		p.LastSyncedAt = timestamppb.New(*src.LastSyncedAt)
	}
	return p
}

// duplicateRefPending returns the claimed duplicate_ref while item sits in
// review awaiting confirmation, "" otherwise. Needs eagerly loaded ItemSessions.
func duplicateRefPending(item *backlogdto.BacklogItemData) string {
	if item.Status != string(domain.BacklogStatusReview) {
		return ""
	}
	return stuck.PendingDuplicateRef(item.ItemSessions)
}

func workflowSuggestionsToProto(in []backlogdto.WorkflowSuggestionData) []*sessionv1.WorkflowSuggestion {
	if len(in) == 0 {
		return nil
	}
	out := make([]*sessionv1.WorkflowSuggestion, len(in))
	for i, w := range in {
		out[i] = &sessionv1.WorkflowSuggestion{
			SuggestionId: w.SuggestionID, ActionType: w.ActionType, Recommendation: w.Recommendation,
			SessionUuid: w.SessionUUID, CreatedAt: timestamppb.New(w.CreatedAt), Dismissed: w.Dismissed,
		}
		if w.TargetStatus != "" {
			ts := w.TargetStatus
			out[i].TargetStatus = &ts
		}
	}
	return out
}

// BacklogItemToProtoOrNil is BacklogItemToProto's nil-safe counterpart:
// BacklogItemToProto dereferences item unconditionally, but
// BacklogItemEventPayload.Item may legitimately be nil (defensive only —
// production publishers always populate it) so every call site here must
// guard first.
func BacklogItemToProtoOrNil(item *backlogdto.BacklogItemData, engine domain.WorkflowEngine, costFor func(tmuxUUID string) float64) *sessionv1.BacklogItem {
	if item == nil {
		return nil
	}
	return BacklogItemToProto(item, engine, costFor)
}

// ActivityNoteDataToProto converts a backlogdto.ActivityNoteData (the payload
// carried by BacklogChangeActivityNoteAdded) to the wire
// sessionv1.BacklogActivityNote. Nil-safe: BacklogItemChange.ActivityNote is
// only guaranteed non-nil when Kind == ChangeActivityNoteAdded, but this is
// called unconditionally from that switch case, so a defensive nil check
// still guards against a caller bug rather than trusting the invariant.
func ActivityNoteDataToProto(n *backlogdto.ActivityNoteData) *sessionv1.BacklogActivityNote {
	if n == nil {
		return nil
	}
	return &sessionv1.BacklogActivityNote{
		Id:                 n.ID,
		Message:            n.Message,
		AuthorSessionUuid:  n.AuthorSessionUUID,
		AuthorSessionTitle: n.AuthorSessionTitle,
		CreatedAt:          timestamppb.New(n.CreatedAt),
	}
}

// ReviewVerdictDataToProto converts a backlogdto.ReviewVerdictData (the payload
// carried by BacklogChangeVerdictRecorded) to the wire sessionv1.ReviewVerdict.
// ReviewVerdictData has no Id/CreatedAt of its own (it is a save-input DTO,
// session/backlogstore), so CreatedAt is set from the event's own
// timestamp and Id is left empty — this mirrors ItemSessionToProto's
// ReviewVerdict-building logic (backlog_service.go) minus those two fields.
func ReviewVerdictDataToProto(v *backlogdto.ReviewVerdictData, occurredAt time.Time) *sessionv1.ReviewVerdict {
	if v == nil {
		return nil
	}
	p := &sessionv1.ReviewVerdict{
		OverallOutcome: string(v.OverallOutcome),
		Summary:        v.Summary,
		// #nosec G115 -- a token count for one review's diff; bounded by realistic
		// diff/LLM-context sizes, nowhere near int32 range.
		DiffTokenCount: int32(v.DiffTokenCount),
		DiffTruncated:  v.DiffTruncated,
		OverrideBy:     v.OverrideBy,
		OverrideReason: v.OverrideReason,
		CreatedAt:      timestamppb.New(occurredAt),
	}
	if v.OverrideAt != nil {
		p.OverrideAt = timestamppb.New(*v.OverrideAt)
	}
	if v.PerCriterion != "" {
		var cvs []domain.CriterionVerdict
		if err := json.Unmarshal([]byte(v.PerCriterion), &cvs); err == nil {
			p.PerCriterion = make([]*sessionv1.CriterionVerdict, len(cvs))
			for i, cv := range cvs {
				p.PerCriterion[i] = &sessionv1.CriterionVerdict{
					// #nosec G115 -- index into one backlog item's acceptance-criteria
					// list, bounded by realistic AC list length (a handful of entries).
					CriterionIndex: int32(cv.CriterionIndex),
					Outcome:        string(cv.Outcome),
					Evidence:       cv.Evidence,
					FailureClass:   string(cv.FailureClass),
					ProposedWaiver: cv.ProposedWaiver,
				}
			}
		}
	}
	return p
}

func DependencyRefsToProto(refs []backlogdto.BacklogItemDependencyRef) []*sessionv1.DependencyInfo {
	out := make([]*sessionv1.DependencyInfo, 0, len(refs))
	for _, r := range refs {
		out = append(out, &sessionv1.DependencyInfo{
			ItemId:   r.ItemID,
			PublicId: r.PublicID,
			Title:    r.Title,
			Status:   r.Status,
		})
	}
	return out
}

// SourceSyncEventToProto converts a SourceSyncEventData to its proto representation.
func SourceSyncEventToProto(ev backlogdto.SourceSyncEventData) *sessionv1.SourceSyncEvent {
	// Counts below are per-sync-run tallies of GitHub issues processed in a single
	// SyncGitHubIssues call, bounded by that run's result-page size — nowhere near
	// int32 overflow.
	p := &sessionv1.SourceSyncEvent{
		Id:           ev.ID,
		StartedAt:    timestamppb.New(ev.StartedAt),
		ItemsCreated: int32(ev.ItemsCreated), // #nosec G115 -- GitHub sync item count for one sync operation, bounded by realistic repo/backlog scale, never attacker-inflated
		ItemsUpdated: int32(ev.ItemsUpdated), // #nosec G115 -- GitHub sync item count for one sync operation, bounded by realistic repo/backlog scale, never attacker-inflated
		ItemsSkipped: int32(ev.ItemsSkipped), // #nosec G115 -- GitHub sync item count for one sync operation, bounded by realistic repo/backlog scale, never attacker-inflated
		ItemsErrored: int32(ev.ItemsErrored), // #nosec G115 -- GitHub sync item count for one sync operation, bounded by realistic repo/backlog scale, never attacker-inflated
		ErrorMessage: ev.ErrorMessage,
	}
	if ev.FinishedAt != nil {
		p.FinishedAt = timestamppb.New(*ev.FinishedAt)
	}
	return p
}

// FileStatStatusToProto maps git.FileStatsBetween's plain-string status
// ("added", "deleted", "renamed", "modified") onto the shared FileStatus
// proto enum used elsewhere for live file-change status.
func FileStatStatusToProto(s string) sessionv1.FileStatus {
	switch s {
	case "added":
		return sessionv1.FileStatus_FILE_STATUS_ADDED
	case "deleted":
		return sessionv1.FileStatus_FILE_STATUS_DELETED
	case "renamed":
		return sessionv1.FileStatus_FILE_STATUS_RENAMED
	case "modified":
		return sessionv1.FileStatus_FILE_STATUS_MODIFIED
	default:
		return sessionv1.FileStatus_FILE_STATUS_UNSPECIFIED
	}
}

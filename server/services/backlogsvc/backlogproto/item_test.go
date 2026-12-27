package backlogproto

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

var (
	t1 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 = t1.Add(time.Hour)
	t3 = t1.Add(2 * time.Hour)
	t4 = t1.Add(3 * time.Hour)
	t5 = t1.Add(4 * time.Hour)
)

func ts(t time.Time) *timestamppb.Timestamp { return timestamppb.New(t) }

func ptr[T any](v T) *T { return &v }

func assertProtoEqual(t *testing.T, want, got proto.Message) {
	t.Helper()
	assert.Truef(t, proto.Equal(want, got), "proto mismatch\nwant: %v\ngot:  %v", want, got)
}

// stubEngine answers AllowedTransitions only and records the fallback it was handed.
type stubEngine struct {
	domain.WorkflowEngine
	fallback *domain.StageConfigSnapshot
}

func (e *stubEngine) AllowedTransitions(from domain.BacklogStatus, fallback *domain.StageConfigSnapshot) []domain.BacklogStatus {
	e.fallback = fallback
	return []domain.BacklogStatus{from + "-next"}
}

const acJSON = `[{"index":2,"text":"ac","status":"waived","waiver_reason":"why","waived_by":"me","waived_at":"2026-01-01T00:00:00Z"}]`

var wantAC = []*sessionv1.AcCriterion{{
	Index: 2, Text: "ac", Status: "waived", WaiverReason: "why", WaivedBy: "me", WaivedAt: "2026-01-01T00:00:00Z",
}}

func fullItemSession() backlogdto.ItemSessionSummary {
	return backlogdto.ItemSessionSummary{
		ID: "is1", SessionUUID: "uuid1", Role: "work", CommitCountSinceSpawn: 3, LastCommitMessage: "msg",
		CreatedAt: t1, StartedAt: &t2, EndedAt: &t3, LastCommitAt: &t4, LastFileTouchAt: &t5,
		PipelineModeSnapshot: "mode", PipelineModeSnapshotHash: "mh", ResolvedProgram: "claude", ResolvedModel: "opus",
		ExecutorSnapshotHash: "eh", ConfiguredProgram: "agy", ExecutorFallbackReason: "fb", CostPriced: true,
		EndReason: "other", FailureCapturePath: "/cap", ErrorDetail: "boom", ClaimantHostID: "host", BaseCommitSha: "abc",
		EstimatedCostUsd: 9,
		ReviewVerdict: &backlogdto.ReviewVerdictSummary{
			ID: "v1", OverallOutcome: "FAIL", Summary: "sum", DiffTokenCount: 7, DiffTruncated: true,
			OverrideBy: "op", OverrideReason: "r", OverrideAt: &t4, CreatedAt: t2,
			PerCriterion: `[{"criterion_index":1,"outcome":"FAIL","evidence":"e","failure_class":"fc","proposed_waiver":true}]`,
		},
		TriageResult: `{"summary":"ts","suggestions":[{"text":"q?","rationale":"question"},{"text":"s","rationale":"why"}],` +
			`"clarifying_questions":["c1"],"tasks":[{"text":"task","estimate":"S","category":"cat"}],"iteration":2,"feedback":"fdb"}`,
		DiagnoseResult: `{"outcome":"filed","summary":"ds","filed_item_id":"bl-1","diagnosed_at":"2026-01-01T00:00:00Z"}`,
	}
}

func wantFullItemSession(cost float64) *sessionv1.ItemSession {
	return &sessionv1.ItemSession{
		Id: "is1", SessionUuid: "uuid1", SessionRole: "work", CommitCountSinceSpawn: 3, LastCommitMessage: "msg",
		CreatedAt: ts(t1), StartedAt: ts(t2), EndedAt: ts(t3), LastCommitAt: ts(t4), LastFileTouchAt: ts(t5),
		PipelineModeSnapshot: "mode", PipelineModeSnapshotHash: "mh", ResolvedProgram: "claude", ResolvedModel: "opus",
		ExecutorSnapshotHash: "eh", ConfiguredProgram: "agy", ExecutorFallbackReason: "fb", CostPriced: true,
		EndReason: "other", FailureCapturePath: "/cap", ErrorDetail: "boom", ClaimantHostId: "host", BaseCommitSha: "abc",
		EstimatedCostUsd: cost,
		ReviewVerdict: &sessionv1.ReviewVerdict{
			Id: "v1", OverallOutcome: "FAIL", Summary: "sum", DiffTokenCount: 7, DiffTruncated: true,
			OverrideBy: "op", OverrideReason: "r", OverrideAt: ts(t4), CreatedAt: ts(t2),
			PerCriterion: []*sessionv1.CriterionVerdict{{CriterionIndex: 1, Outcome: "FAIL", Evidence: "e", FailureClass: "fc", ProposedWaiver: true}},
		},
		TriageResult: &sessionv1.TriageResult{
			Summary:             "ts",
			Suggestions:         []*sessionv1.TriageSuggestion{{Text: "q?", Rationale: "question"}, {Text: "s", Rationale: "why"}},
			ClarifyingQuestions: []string{"c1", "q?"},
			Tasks:               []*sessionv1.TriageTask{{Text: "task", Estimate: "S", Category: "cat"}},
			Iteration:           2, Feedback: "fdb",
		},
		DiagnoseResult: &sessionv1.DiagnoseResult{Outcome: "filed", Summary: "ds", FiledItemId: "bl-1", DiagnosedAt: ts(t1)},
	}
}

func TestItemSessionToProto(t *testing.T) {
	t.Parallel()
	t.Run("persisted cost when no live lookup", func(t *testing.T) {
		t.Parallel()
		assertProtoEqual(t, wantFullItemSession(9), ItemSessionToProto(fullItemSession(), nil))
	})
	t.Run("live cost wins", func(t *testing.T) {
		t.Parallel()
		got := ItemSessionToProto(fullItemSession(), func(id string) float64 {
			assert.Equal(t, "uuid1", id)
			return 4
		})
		assertProtoEqual(t, wantFullItemSession(4), got)
	})
	t.Run("invalid triage JSON and empty fields are skipped", func(t *testing.T) {
		t.Parallel()
		got := ItemSessionToProto(backlogdto.ItemSessionSummary{CreatedAt: t1, TriageResult: "{", DiagnoseResult: "{"},
			func(string) float64 { t.Fatal("no session uuid, no cost lookup"); return 0 })
		assertProtoEqual(t, &sessionv1.ItemSession{CreatedAt: ts(t1)}, got)
	})
}

func fullItem() *backlogdto.BacklogItemData {
	return &backlogdto.BacklogItemData{
		ID: "id", PublicIDRaw: "bl-9", Title: "title", Description: "desc", AcceptanceCriteria: acJSON, Priority: 2,
		Status: "review", RepoPath: "/repo", BaseBranch: "main", SkipReviewGate: true, SkipPlanning: true,
		AutoSpawnSession: true, AutoCreatePR: true, AutoApprovePlan: true, ReworkCapOverride: ptr(7),
		IsIntegrationChild: true, IntegrationChildID: "child", CostBudgetThresholdUsd: ptr(1.5), PipelineMode: "pm",
		Category: "cat", PlanApproved: true, PlanApprovedAt: &t3, PlanArtifactsPath: "/plan",
		PlanRejectionReason: "nope", PlanRejectedAt: &t4, Notes: "notes", ExternalID: "ext", ExternalURL: "http://x",
		Labels: []string{"l"}, ArchivedAt: &t5, SourceID: "src", SourcePluginID: "plug", PrURL: "http://pr",
		PrNumber: 42, ClaimingHostID: "host", CreatedAt: t1, UpdatedAt: t2, HasPendingGuidanceRequests: true,
		WorkflowSuggestions: `[{"suggestion_id":"s1","action_type":"a","recommendation":"rec","target_status":"done","session_uuid":"su","created_at":"2026-01-01T00:00:00Z","dismissed":true}]`,
		ItemSessions: []backlogdto.ItemSessionSummary{
			{ID: "a", CreatedAt: t1, EstimatedCostUsd: 1, VerificationNotes: "duplicate_ref=bl-2 because"},
			{ID: "b", CreatedAt: t1, EstimatedCostUsd: 2},
		},
		StatusEvents: []backlogdto.BacklogStatusEventData{{
			ID: "e1", FromStatus: "a", ToStatus: "review", TriggeredBy: "t", CreatedAt: t3, Note: ptr("n"),
			StageNameSnapshot: ptr("Review"), AllowedTransitionsSnapshot: []string{"done"},
		}},
		ProgressNotes: []backlogdto.ProgressNoteData{{ID: "p1", CriterionIndex: 1, Note: "note", Status: "met", CreatedAt: t2}},
		ActivityNotes: []backlogdto.ActivityNoteData{{ID: "n1", Message: "m", AuthorSessionUUID: "au", AuthorSessionTitle: "at", CreatedAt: t4}},
	}
}

func wantItemSessions() []*sessionv1.ItemSession {
	return []*sessionv1.ItemSession{
		{Id: "a", CreatedAt: ts(t1), EstimatedCostUsd: 1},
		{Id: "b", CreatedAt: ts(t1), EstimatedCostUsd: 2},
	}
}

func TestBacklogItemToProto(t *testing.T) {
	t.Parallel()
	engine := &stubEngine{}
	want := &sessionv1.BacklogItem{
		Id: "id", PublicId: "bl-9", Title: "title", Description: "desc", AcceptanceCriteria: wantAC, Priority: 2,
		Status: "review", RepoPath: "/repo", BaseBranch: ptr("main"), SkipReviewGate: true, SkipPlanning: true,
		AutoSpawnSession: true, AutoCreatePr: true, AutoApprovePlan: true, ReworkCapOverride: ptr(int32(7)),
		IsIntegrationChild: true, IntegrationChildId: "child", CostBudgetThresholdUsd: ptr(1.5),
		PipelineMode: ptr("pm"), Category: ptr("cat"), PlanApproved: true, PlanApprovedAt: ts(t3),
		PlanArtifactsPath: "/plan", PlanRejectionReason: "nope", PlanRejectedAt: ts(t4), Notes: "notes",
		ExternalId: "ext", ExternalUrl: ptr("http://x"), Labels: []string{"l"}, ArchivedAt: ts(t5), SourceId: "src",
		PluginId: "plug", PrUrl: "http://pr", PrNumber: 42, ClaimingHostId: "host", CreatedAt: ts(t1),
		UpdatedAt: ts(t2), HasPendingGuidanceRequests: true, AllowedTransitions: []string{"review-next"},
		DuplicateRef: "bl-2", DuplicatePending: true,
		WorkflowSuggestions: []*sessionv1.WorkflowSuggestion{{
			SuggestionId: "s1", ActionType: "a", Recommendation: "rec", TargetStatus: ptr("done"), SessionUuid: "su", CreatedAt: ts(t1), Dismissed: true,
		}},
		ItemSessions: wantItemSessions(), TotalEstimatedCostUsd: 3,
		StatusEvents: []*sessionv1.BacklogStatusEvent{{
			Id: "e1", FromStatus: "a", ToStatus: "review", TriggeredBy: "t", CreatedAt: ts(t3), Note: ptr("n"),
			StageNameSnapshot: ptr("Review"), AllowedTransitionsSnapshot: []string{"done"},
		}},
		ProgressNotes: []*sessionv1.BacklogProgressNote{{Id: "p1", CriterionIndex: 1, Note: "note", Status: "met", CreatedAt: ts(t2)}},
		ActivityNotes: []*sessionv1.BacklogActivityNote{{Id: "n1", Message: "m", AuthorSessionUuid: "au", AuthorSessionTitle: "at", CreatedAt: ts(t4)}},
	}

	assertProtoEqual(t, want, BacklogItemToProto(fullItem(), engine, nil))
	assert.NotNil(t, engine.fallback, "the item's status events feed the engine fallback")
	assertProtoEqual(t, want, BacklogItemToProtoOrNil(fullItem(), engine, nil))
	assert.Nil(t, BacklogItemToProtoOrNil(nil, engine, nil))

	done := fullItem()
	done.Status = "done"
	got := BacklogItemToProto(done, engine, nil)
	assert.Empty(t, got.DuplicateRef, "a duplicate ref is only pending in review")
	assert.False(t, got.DuplicatePending)
}

func TestBacklogItemSummaryToProto(t *testing.T) {
	t.Parallel()
	engine := &stubEngine{}
	got := BacklogItemSummaryToProto(&backlogdto.BacklogItemSummary{
		ID: "id", PublicIDRaw: "bl-9", ExternalID: "ext", ExternalURL: "http://x", SourcePluginID: "plug",
		HasPendingGuidanceRequests: true, Labels: []string{"l"}, Title: "title", Status: "ready", Priority: 2,
		RepoPath: "/repo", AcceptanceCriteria: acJSON, Notes: "notes", PrURL: "http://pr", PrNumber: 42,
		CreatedAt: t1, UpdatedAt: t2, ArchivedAt: &t5, SkipPlanning: true, PlanApproved: true,
		PlanArtifactsPath: "/plan", PlanRejectionReason: "nope", IsIntegrationChild: true, IntegrationChildID: "child",
		ItemSessions: []backlogdto.ItemSessionSummary{{ID: "a", CreatedAt: t1, EstimatedCostUsd: 1}, {ID: "b", CreatedAt: t1, EstimatedCostUsd: 2}},
	}, engine, nil)

	assertProtoEqual(t, &sessionv1.BacklogItem{
		Id: "id", PublicId: "bl-9", ExternalId: "ext", ExternalUrl: ptr("http://x"), PluginId: "plug",
		HasPendingGuidanceRequests: true, Labels: []string{"l"}, Title: "title", Status: "ready", Priority: 2,
		RepoPath: "/repo", AcceptanceCriteria: wantAC, Notes: "notes", PrUrl: "http://pr", PrNumber: 42,
		CreatedAt: ts(t1), UpdatedAt: ts(t2), ArchivedAt: ts(t5), SkipPlanning: true, PlanApproved: true,
		PlanArtifactsPath: "/plan", PlanRejectionReason: "nope", IsIntegrationChild: true, IntegrationChildId: "child",
		AllowedTransitions: []string{"ready-next"}, ItemSessions: wantItemSessions(), TotalEstimatedCostUsd: 3,
	}, got)
	assert.Nil(t, engine.fallback, "a summary has no status events to rebuild a fallback from")
}

func TestSmallItemConverters(t *testing.T) {
	t.Parallel()
	ac := AcCriteriaToProto([]domain.AcCriterion{{Index: 2, Text: "ac", Status: "waived", WaiverReason: "why", WaivedBy: "me", WaivedAt: "2026-01-01T00:00:00Z"}})
	assert.Len(t, ac, 1)
	assertProtoEqual(t, wantAC[0], ac[0])

	src := &backlogdto.ItemSourceData{
		ID: "s", PluginID: "p", DisplayName: "d", Enabled: true, ForwardSyncEnabled: true, BackwardSyncEnabled: true,
		ForwardSyncCloseLabel: "l", TokenConfigured: true, LastSyncedAt: &t3, CreatedAt: t1, UpdatedAt: t2,
	}
	assertProtoEqual(t, &sessionv1.ItemSource{
		Id: "s", PluginId: "p", DisplayName: "d", Enabled: true, ForwardSyncEnabled: true, BackwardSyncEnabled: true,
		ForwardSyncCloseLabel: "l", TokenConfigured: true, LastSyncedAt: ts(t3), CreatedAt: ts(t1), UpdatedAt: ts(t2),
	}, ItemSourceToProto(src))

	deps := DependencyRefsToProto([]backlogdto.BacklogItemDependencyRef{{ItemID: "i", PublicID: "bl-1", Title: "t", Status: "done"}})
	assert.Len(t, deps, 1)
	assertProtoEqual(t, &sessionv1.DependencyInfo{ItemId: "i", PublicId: "bl-1", Title: "t", Status: "done"}, deps[0])

	assert.Nil(t, ActivityNoteDataToProto(nil))
	assert.Nil(t, ReviewVerdictDataToProto(nil, t1))
	assertProtoEqual(t, &sessionv1.ReviewVerdict{
		OverallOutcome: "PASS", Summary: "s", DiffTokenCount: 5, DiffTruncated: true, OverrideBy: "b",
		OverrideReason: "r", OverrideAt: ts(t2), CreatedAt: ts(t1),
		PerCriterion: []*sessionv1.CriterionVerdict{{CriterionIndex: 1, Outcome: "PASS", Evidence: "e", FailureClass: "fc", ProposedWaiver: true}},
	}, ReviewVerdictDataToProto(&backlogdto.ReviewVerdictData{
		OverallOutcome: "PASS", Summary: "s", DiffTokenCount: 5, DiffTruncated: true, OverrideBy: "b", OverrideReason: "r", OverrideAt: &t2,
		PerCriterion: `[{"criterion_index":1,"outcome":"PASS","evidence":"e","failure_class":"fc","proposed_waiver":true}]`,
	}, t1))

	assertProtoEqual(t, &sessionv1.SourceSyncEvent{
		Id: "e", StartedAt: ts(t1), FinishedAt: ts(t2), ItemsCreated: 1, ItemsUpdated: 2, ItemsSkipped: 3, ItemsErrored: 4, ErrorMessage: "m",
	}, SourceSyncEventToProto(backlogdto.SourceSyncEventData{
		ID: "e", StartedAt: t1, FinishedAt: &t2, ItemsCreated: 1, ItemsUpdated: 2, ItemsSkipped: 3, ItemsErrored: 4, ErrorMessage: "m",
	}))

	for in, want := range map[string]sessionv1.FileStatus{
		"added":    sessionv1.FileStatus_FILE_STATUS_ADDED,
		"deleted":  sessionv1.FileStatus_FILE_STATUS_DELETED,
		"renamed":  sessionv1.FileStatus_FILE_STATUS_RENAMED,
		"modified": sessionv1.FileStatus_FILE_STATUS_MODIFIED,
		"other":    sessionv1.FileStatus_FILE_STATUS_UNSPECIFIED,
	} {
		assert.Equal(t, want, FileStatStatusToProto(in), in)
	}
}

func TestBacklogItemToProto_should_OmitTargetStatus_When_Empty(t *testing.T) {
	t.Parallel()
	item := fullItem()
	item.WorkflowSuggestions = `[{"suggestion_id":"s1","action_type":"operator_note","recommendation":"rec","session_uuid":"su","created_at":"2026-01-01T00:00:00Z"}]`
	got := BacklogItemToProto(item, &stubEngine{}, nil)
	require.Len(t, got.WorkflowSuggestions, 1)
	assert.Nil(t, got.WorkflowSuggestions[0].TargetStatus)
}

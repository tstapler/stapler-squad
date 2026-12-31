package steer

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func verdictsJSON(t *testing.T, vs ...domain.CriterionVerdict) string {
	t.Helper()
	b, err := json.Marshal(vs)
	require.NoError(t, err)
	return string(b)
}

func TestFlaggedForOwner_should_SkipCriteriaAlreadyDoneOrWaived(t *testing.T) {
	t.Parallel()
	criteria := []domain.AcCriterion{
		{Index: 0, Status: domain.AcStatusWaived},
		{Index: 1, Status: domain.AcStatusPending},
		{Index: 2, Status: domain.AcStatusPending},
	}
	raw := verdictsJSON(t,
		domain.CriterionVerdict{CriterionIndex: 0, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassUnattainable},
		domain.CriterionVerdict{CriterionIndex: 1, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassEnvironmental},
		domain.CriterionVerdict{CriterionIndex: 2, Outcome: domain.ReviewVerdictFail},
	)
	got := FlaggedForOwner(raw, criteria)
	require.Len(t, got, 1)
	assert.Equal(t, 1, got[0].CriterionIndex)
}

func TestFlaggedForOwner_should_MatchStoredNumber_When_CriteriaAreGapped(t *testing.T) {
	t.Parallel()
	criteria := []domain.AcCriterion{{Index: 0, Status: domain.AcStatusDone}, {Index: 5, Status: domain.AcStatusPending}}
	raw := verdictsJSON(t, domain.CriterionVerdict{CriterionIndex: 5, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassUnattainable})
	got := FlaggedForOwner(raw, criteria)
	require.Len(t, got, 1)
	assert.Equal(t, 5, got[0].CriterionIndex)
}

func TestEscalateVerdictToOwner_should_AskOnce_And_HonourTheAnswer(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestHandlers(t, activeSessionUUIDPrimary, "claude")
	storage := svc.storage
	ctx := context.Background()
	raw, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "c", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "t", Status: string(domain.BacklogStatusReview), AcceptanceCriteria: raw})
	require.NoError(t, err)
	flagged := []domain.CriterionVerdict{{CriterionIndex: 0, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassUnattainable, Evidence: "cannot reproduce"}}

	require.True(t, svc.EscalateVerdictToOwner(ctx, item, flagged), "first call parks and raises a request")
	require.True(t, svc.EscalateVerdictToOwner(ctx, item, flagged), "a pending request keeps it parked")
	rows, _, _, err := storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1, "the sweep must not raise a duplicate request")
	idx, isWaiver := domain.ParseOwnerActionWaiver(rows[0].QuestionText)
	assert.True(t, isWaiver)
	assert.Equal(t, []int{0}, idx)
	assert.Contains(t, rows[0].Options, domain.OwnerActionWaiveResponse)

	_, err = storage.AnswerGuidanceRequest(ctx, mustParseUUID(t, rows[0].ID), ownerChoiceFixed)
	require.NoError(t, err)
	assert.False(t, svc.EscalateVerdictToOwner(ctx, item, flagged), "owner fixed it: rework may proceed")
}

func TestEscalateVerdictToOwner_should_NameEveryFlaggedCriterion(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestHandlers(t, activeSessionUUIDPrimary, "claude")
	ctx := context.Background()
	item, err := svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "t", Status: string(domain.BacklogStatusReview), AcceptanceCriteria: "[]"})
	require.NoError(t, err)
	flagged := []domain.CriterionVerdict{
		{CriterionIndex: 0, FailureClass: domain.FailureClassUnattainable, Evidence: "no repro"},
		{CriterionIndex: 1, FailureClass: domain.FailureClassEnvironmental, Evidence: "no creds"},
		{CriterionIndex: 3, FailureClass: domain.FailureClassUnrelatedFailure, Evidence: "flake"},
	}

	require.True(t, svc.EscalateVerdictToOwner(ctx, item, flagged))
	rows, _, _, err := svc.storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	for _, want := range []string{"[waive criterion 1, 4]", "criterion 1 cannot", "no repro", "criterion 2 cannot", "no creds", "criterion 4 cannot", "flake"} {
		assert.Contains(t, rows[0].QuestionText, want)
	}
	marked, ok := domain.ParseOwnerActionWaiver(rows[0].QuestionText)
	require.True(t, ok)
	assert.Equal(t, []int{0, 3}, marked, "an environmental failure is named but not offered for waiver")

	_, err = svc.storage.AnswerGuidanceRequest(ctx, mustParseUUID(t, rows[0].ID), "close it out")
	require.NoError(t, err)
	require.True(t, svc.EscalateVerdictToOwner(ctx, item, flagged))
	rows, _, _, err = svc.storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	assert.Len(t, rows, 2, "an answer that applied nothing is asked again")
}

func mustParseUUID(t *testing.T, id string) uuid.UUID {
	t.Helper()
	parsed, err := uuid.Parse(id)
	require.NoError(t, err)
	return parsed
}

func TestEscalateVerdictToOwner_should_KeepFullEvidence_When_LongerThan300Runes(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestHandlers(t, activeSessionUUIDPrimary, "claude")
	storage := svc.storage
	ctx := context.Background()
	raw, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "c", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "t", Status: string(domain.BacklogStatusReview), AcceptanceCriteria: raw})
	require.NoError(t, err)
	evidence := strings.Repeat("e", 500) + " END"
	flagged := []domain.CriterionVerdict{{CriterionIndex: 0, Outcome: domain.ReviewVerdictFail, FailureClass: domain.FailureClassUnattainable, Evidence: evidence}}

	require.True(t, svc.EscalateVerdictToOwner(ctx, item, flagged))
	rows, _, _, err := storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].QuestionText, evidence, "the page expands long text, so storage must not truncate it")
}

func TestEscalateVerdictToOwner_should_NotParkTheItem_When_NothingIsFlagged(t *testing.T) {
	t.Parallel()
	h := New(Deps{})

	assert.False(t, h.EscalateVerdictToOwner(context.Background(), &backlogdto.BacklogItemData{}, nil))
}

// The bus is optional: with none installed the request is still raised, without a publish.
func TestEscalateVerdictToOwner_should_RaiseTheRequest_When_NoEventBusIsInstalled(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	h := New(Deps{Storage: storage, EventBus: func() *events.EventBus { return nil }})
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "t", Status: string(domain.BacklogStatusReview)})
	require.NoError(t, err)

	require.True(t, h.EscalateVerdictToOwner(ctx, item, []domain.CriterionVerdict{{FailureClass: domain.FailureClassUnattainable}}))

	rows, _, _, err := storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, item.ID, 0)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

// An agent writes an ask's title, so it must never count as an earlier escalation.
func TestPriorEscalation_should_IgnoreBatchedAsk_When_TitleMatchesQuestion(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestHandlers(t, activeSessionUUIDPrimary, "claude")
	ctx := context.Background()
	item, err := svc.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "t", Status: string(domain.BacklogStatusReview)})
	require.NoError(t, err)
	const question = "Reviewer says criterion 1 cannot be fixed by more rework."
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: item.ID, Title: question,
		Questions: []domain.AskQuestion{{ID: "q1", Kind: domain.AskKindText, Prompt: "why?"}},
	})
	require.NoError(t, err)
	_, _, err = svc.storage.CreateAsk(ctx, domain.CreateAskInput{Spec: spec})
	require.NoError(t, err)

	_, found := svc.priorEscalation(ctx, item.ID, question, nil)
	assert.False(t, found)
}

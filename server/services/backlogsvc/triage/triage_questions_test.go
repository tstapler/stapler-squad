package triage

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

const triageQuestionsJSON = `[
 {"id":"x","kind":"text","prompt":"Which region?"},
 {"kind":"waive_criterion","prompt":"Waive the post-merge check?","criterion":1,"evidence":"needs prod"},
 {"kind":"waive_criterion","prompt":"Waive a missing one?","criterion":9},
 {"kind":"single","prompt":"No options given"}
]`

func triageAskSetup(t *testing.T, stages ...string) (*TriageHandlers, string) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	acs, err := domain.SerializeAcCriteria([]domain.AcCriterion{
		{Index: 0, Text: "unit test passes", Status: domain.AcStatusPending},
		{Index: 1, Text: "verified in prod after merge", Status: domain.AcStatusPending},
	})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "ask item", Status: string(domain.BacklogStatusReady), AcceptanceCriteria: acs,
	})
	require.NoError(t, err)
	h := newTestHandlers(t, storage)
	for _, s := range stages {
		h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, s, true)
	}
	return h, item.ID
}

func askedSpec(t *testing.T, h *TriageHandlers, itemID string) (domain.AskSpec, string) {
	t.Helper()
	rows, err := h.storage.ListAllPendingGuidanceRequests(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].ItemID)
	require.Equal(t, itemID, rows[0].ItemID.String())
	spec, err := domain.ParseStoredAskSpec(rows[0].AskSpecJSON, rows[0].ContextJSON)
	require.NoError(t, err)
	return spec, rows[0].ID
}

func suggestionTexts(r *pipeline.HeadlessTriageResult) []string {
	out := make([]string, 0, len(r.Suggestions))
	for _, s := range r.Suggestions {
		out = append(out, s.Text)
	}
	return out
}

func triageResultWith(questions string) *pipeline.HeadlessTriageResult {
	return &pipeline.HeadlessTriageResult{Questions: json.RawMessage(questions)}
}

func TestAskTriageQuestions_should_FileOneAsk_And_KeepTheRestAsSuggestions(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool, config.AskOwnerStageEffects)
	result := triageResultWith(triageQuestionsJSON)

	assert.True(t, h.askTriageQuestions(t.Context(), itemID, result))

	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 2)
	assert.Equal(t, "Which region?", spec.Questions[0].Prompt)
	require.NotNil(t, spec.Questions[1].Target)
	assert.Equal(t, domain.CriterionTextHash("verified in prod after merge"), spec.Questions[1].Target.Hash)
	assert.Equal(t, []string{"Waive a missing one?", "No options given"}, suggestionTexts(result))
}

func TestAskTriageQuestions_should_LeaveOutEffectQuestions_When_EffectsAreOff(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	// stage:effects defaults on with stage:ui, so switch it off explicitly.
	h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageEffects, false)
	result := triageResultWith(triageQuestionsJSON)

	h.askTriageQuestions(t.Context(), itemID, result)

	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Len(t, result.Suggestions, 3)
}

func TestAskTriageQuestions_should_KeepThemAsSuggestions_When_TheToolStageIsOff(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI)
	result := triageResultWith(triageQuestionsJSON)

	assert.True(t, h.askTriageQuestions(t.Context(), itemID, result))

	rows, err := h.storage.ListAllPendingGuidanceRequests(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rows)
	assert.Len(t, result.Suggestions, 4)
}

func TestAskTriageQuestions_should_NotAddToAnOpenAsk_AndSkipAnsweredQuestions(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	first := triageResultWith(`[{"kind":"text","prompt":"Which region?"}]`)
	assert.False(t, h.askTriageQuestions(t.Context(), itemID, first))
	_, rowID := askedSpec(t, h, itemID)

	again := triageResultWith(`[{"kind":"text","prompt":"Which zone?"}]`)
	assert.True(t, h.askTriageQuestions(t.Context(), itemID, again))
	assert.Equal(t, []string{"Which zone?"}, suggestionTexts(again))

	applied, err := h.storage.AnswerAsk(t.Context(), uuid.MustParse(rowID),
		[]domain.AskAnswer{{QuestionID: "q1", Text: "west"}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}, "Answered 1 question(s)")
	require.NoError(t, err)
	require.True(t, applied)

	retriage := triageResultWith(`[{"kind":"text","prompt":"Which region?"},{"kind":"text","prompt":"Which zone?"}]`)
	assert.True(t, h.askTriageQuestions(t.Context(), itemID, retriage))
	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Equal(t, "Which zone?", spec.Questions[0].Prompt)
}

func TestParseHeadlessTriageResult_should_SurviveAMalformedQuestionsField(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	result, err := pipeline.ParseHeadlessTriageResult(`{"summary":"s","questions":"none"}`)
	require.NoError(t, err)
	assert.Equal(t, "s", result.Summary)
	assert.False(t, h.askTriageQuestions(t.Context(), itemID, &result))
}

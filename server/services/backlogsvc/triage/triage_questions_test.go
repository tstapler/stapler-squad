package triage

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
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

// ask runs the filing with the fresh-triage defaults.
func (h *TriageHandlers) ask(t *testing.T, itemID string, result *pipeline.HeadlessTriageResult) bool {
	t.Helper()
	return h.askTriageQuestions(t.Context(), itemID, result, triageAskMode{allowWaive: true})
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

	assert.True(t, h.ask(t, itemID, result))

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
	result := triageResultWith(triageQuestionsJSON)

	h.ask(t, itemID, result)

	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Len(t, result.Suggestions, 3)
}

func TestAskTriageQuestions_should_KeepThemAsSuggestions_When_TheToolStageIsOff(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI)
	result := triageResultWith(triageQuestionsJSON)

	assert.True(t, h.ask(t, itemID, result))

	rows, err := h.storage.ListAllPendingGuidanceRequests(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rows)
	assert.Len(t, result.Suggestions, 4)
}

func TestAskTriageQuestions_should_NotAddToAnOpenAsk_AndSkipAnsweredQuestions(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	first := triageResultWith(`[{"kind":"text","prompt":"Which region?"}]`)
	assert.False(t, h.ask(t, itemID, first))
	_, rowID := askedSpec(t, h, itemID)

	again := triageResultWith(`[{"kind":"text","prompt":"Which zone?"}]`)
	assert.True(t, h.ask(t, itemID, again))
	assert.Equal(t, []string{"Which zone?"}, suggestionTexts(again))

	applied, err := h.storage.AnswerAsk(t.Context(), uuid.MustParse(rowID),
		[]domain.AskAnswer{{QuestionID: "q1", Text: "west"}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}, "Answered 1 question(s)")
	require.NoError(t, err)
	require.True(t, applied)

	retriage := triageResultWith(`[{"kind":"text","prompt":"Which region?"},{"kind":"text","prompt":"Which zone?"}]`)
	assert.True(t, h.ask(t, itemID, retriage))
	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Equal(t, "Which zone?", spec.Questions[0].Prompt)
	assert.Equal(t, []string{"Which region?"}, suggestionTexts(retriage))
}

func TestTriggerTriage_should_FileTheQuestionsAsOneAsk(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	h := newTestHandlers(t, storage)
	h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageUI, true)
	h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageTool, true)
	h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageEffects, true)
	h.SetHeadlessPool(&fakeHeadlessPool{response: `{"summary":"s","acceptance_criteria":[{"index":0,"text":"go test ./... passes","status":"pending"}],` +
		`"questions":[{"kind":"text","prompt":"Which region?"},{"kind":"waive_criterion","prompt":"Waive it?","criterion":0}]}`})
	done := make(chan struct{})
	h.SetTriageCompleteHook(func(string) { close(done) })
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "needs answers", Status: string(domain.BacklogStatusIdea), RepoPath: t.TempDir(),
	})
	require.NoError(t, err)

	_, err = h.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("triage goroutine did not finish")
	}

	spec, _ := askedSpec(t, h, item.ID)
	assert.Len(t, spec.Questions, 2, "one ask holds both questions")
}

func TestParseHeadlessTriageResult_should_SurviveAMalformedQuestionsField(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	result, err := pipeline.ParseHeadlessTriageResult(`{"summary":"s","questions":"none"}`)
	require.NoError(t, err)
	assert.Equal(t, "s", result.Summary)
	assert.False(t, h.ask(t, itemID, &result))
}

func TestAskTriageQuestions_should_FollowAFlagFlip_When_TheHandlersAreAlreadyBuilt(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t)
	live := &config.Config{}
	h.askOwnerOn = live.AskOwner
	assert.True(t, h.ask(t, itemID, triageResultWith(`[{"kind":"text","prompt":"Before the flip?"}]`)))

	live.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageUI, true)
	live.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageTool, true)
	assert.False(t, h.ask(t, itemID, triageResultWith(`[{"kind":"text","prompt":"After the flip?"}]`)))

	spec, _ := askedSpec(t, h, itemID)
	assert.Equal(t, "After the flip?", spec.Questions[0].Prompt)
}

func TestAskTriageQuestions_should_KeepTheOthers_When_OneElementIsMistyped(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	result := triageResultWith(`[{"kind":"text","prompt":"Which region?"},{"kind":"single","prompt":"Bad options","options":"a,b"},"Bare string?",7]`)

	assert.True(t, h.ask(t, itemID, result))

	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Equal(t, []string{"Bad options", "Bare string?"}, suggestionTexts(result))
}

func TestAskTriageQuestions_should_AskOnlyTheNewQuestion_When_AnAnsweredEffectQuestionRepeats(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool, config.AskOwnerStageEffects)
	const waive = `{"kind":"waive_criterion","prompt":"Waive the post-merge check?","criterion":1,"evidence":"needs prod"}`
	require.False(t, h.ask(t, itemID, triageResultWith(`[`+waive+`]`)))
	_, rowID := askedSpec(t, h, itemID)
	applied, err := h.storage.AnswerAsk(t.Context(), uuid.MustParse(rowID),
		[]domain.AskAnswer{{QuestionID: "q1", Choices: []string{domain.ChoiceKeep}}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}, "Answered 1 question(s)")
	require.NoError(t, err)
	require.True(t, applied)

	again := triageResultWith(`[` + waive + `,{"kind":"item_disposition","prompt":"Close or retry?"}]`)
	assert.True(t, h.ask(t, itemID, again))

	spec, _ := askedSpec(t, h, itemID)
	require.Len(t, spec.Questions, 1)
	assert.Equal(t, "Close or retry?", spec.Questions[0].Prompt)
	require.NotNil(t, spec.Questions[0].Target)
	assert.Equal(t, []string{"Waive the post-merge check?"}, suggestionTexts(again))
}

func TestTriageAskTitle_should_StayValidUTF8WithinTheLimit_When_TheTitleIsLongAndMultibyte(t *testing.T) {
	t.Parallel()
	title := triageAskTitle(&backlogdto.BacklogItemData{Title: strings.Repeat("\u65e5", 100)})
	assert.LessOrEqual(t, len(title), 200)
	assert.Greater(t, len(title), 196)
	assert.True(t, utf8.ValidString(title))
}

type triageRun struct {
	h       *TriageHandlers
	pool    *fakeHeadlessPool
	itemID  string
	spawned atomic.Int32
}

func newTriageRun(t *testing.T, response string, item backlogdto.BacklogItemData) *triageRun {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	run := &triageRun{h: newTestHandlers(t, storage), pool: &fakeHeadlessPool{response: response}}
	for _, stage := range []string{config.AskOwnerStageUI, config.AskOwnerStageTool, config.AskOwnerStageEffects} {
		run.h.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, stage, true)
	}
	run.h.SetHeadlessPool(run.pool)
	run.h.spawnSessionFromItem = func(context.Context, *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error) {
		run.spawned.Add(1)
		return connect.NewResponse(&sessionv1.SpawnSessionFromItemResponse{}), nil
	}
	item.Title, item.Status, item.RepoPath = "needs answers", string(domain.BacklogStatusIdea), t.TempDir()
	created, err := storage.CreateBacklogItem(t.Context(), item)
	require.NoError(t, err)
	run.itemID = created.ID
	return run
}

func (r *triageRun) trigger(t *testing.T, req *sessionv1.TriggerTriageRequest) {
	t.Helper()
	done := make(chan struct{})
	r.h.SetTriageCompleteHook(func(string) { close(done) })
	req.ItemId = r.itemID
	_, err := r.h.TriggerTriage(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("triage goroutine did not finish")
	}
}

func (r *triageRun) persisted(t *testing.T) pipeline.HeadlessTriageResult {
	t.Helper()
	sessions, err := r.h.storage.ListItemSessions(t.Context(), r.itemID)
	require.NoError(t, err)
	result, ok := findPriorTriageResult(sessions)
	require.True(t, ok)
	return result
}

const triageResultHead = `{"summary":"s","acceptance_criteria":[{"index":0,"text":"go test ./... passes","status":"pending"}]`

func TestTriggerTriage_should_StillSpawnAndApprove_When_ItFilesAnAsk(t *testing.T) {
	t.Parallel()
	run := newTriageRun(t, triageResultHead+`,"questions":[{"kind":"item_disposition","prompt":"Still wanted?"},{"kind":"single","prompt":"No options"}]}`,
		backlogdto.BacklogItemData{AutoSpawnSession: true, AutoApprovePlan: true})

	run.trigger(t, &sessionv1.TriggerTriageRequest{})

	spec, _ := askedSpec(t, run.h, run.itemID)
	require.Len(t, spec.Questions, 1)
	require.NotNil(t, spec.Questions[0].Target)
	assert.Equal(t, domain.ItemStatusHash("ready"), spec.Questions[0].Target.Hash)
	result := run.persisted(t)
	assert.Equal(t, []string{"No options"}, suggestionTexts(&result))
	item, err := run.h.storage.GetBacklogItem(t.Context(), run.itemID)
	require.NoError(t, err)
	assert.True(t, item.PlanApproved)
	assert.EqualValues(t, 1, run.spawned.Load())
}

func TestTriggerTriage_should_NotFileAWaiveOrRepeatAskedQuestions_When_Retriaging(t *testing.T) {
	t.Parallel()
	run := newTriageRun(t, triageResultHead+`,"questions":[{"kind":"text","prompt":"Which region?"}]}`, backlogdto.BacklogItemData{})
	run.trigger(t, &sessionv1.TriggerTriageRequest{})
	_, rowID := askedSpec(t, run.h, run.itemID)
	applied, err := run.h.storage.AnswerAsk(t.Context(), uuid.MustParse(rowID),
		[]domain.AskAnswer{{QuestionID: "q1", Text: "west"}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}, "Answered 1 question(s)")
	require.NoError(t, err)
	require.True(t, applied)

	run.pool.response = `{"summary":"s2","questions":[{"kind":"waive_criterion","prompt":"Waive it?","criterion":0}]}`
	run.trigger(t, &sessionv1.TriggerTriageRequest{Feedback: "tighten it"})

	rows, err := run.h.storage.ListAllPendingGuidanceRequests(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rows)
	result := run.persisted(t)
	assert.Contains(t, suggestionTexts(&result), "Waive it?")
	prompt := run.pool.calls[len(run.pool.calls)-1].userPrompt
	assert.Contains(t, prompt, "## Already asked the owner")
	assert.Contains(t, prompt, `- "Which region?": owner's decision: "west"`)
	assert.Contains(t, prompt, "Do not use waive_criterion")
}

func TestTriggerTriage_should_FileNoAsk_When_RetriagingFromChat(t *testing.T) {
	t.Parallel()
	run := newTriageRun(t, triageResultHead+`}`, backlogdto.BacklogItemData{})
	run.trigger(t, &sessionv1.TriggerTriageRequest{})

	run.pool.response = `{"summary":"s2","questions":[{"kind":"text","prompt":"Which region?"}]}`
	run.trigger(t, &sessionv1.TriggerTriageRequest{Feedback: "more", ChatMode: true})

	rows, err := run.h.storage.ListAllPendingGuidanceRequests(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rows)
	result := run.persisted(t)
	assert.Equal(t, []string{"Which region?"}, suggestionTexts(&result))
	assert.NotContains(t, run.pool.calls[len(run.pool.calls)-1].userPrompt, "- questions:")
}

func TestAskedQuestionsSection_should_SayWhatBecameOfEachQuestion(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	require.False(t, h.ask(t, itemID, triageResultWith(
		`[{"kind":"single","prompt":"Which store?","options":["sqlite","postgres"]},{"kind":"text","prompt":"Which region?"}]`)))
	_, rowID := askedSpec(t, h, itemID)

	open := h.askedQuestionsSection(t.Context(), itemID)
	assert.Contains(t, open, `- "Which store?": already asked, awaiting the owner's answer`)

	applied, err := h.storage.AnswerAsk(t.Context(), uuid.MustParse(rowID),
		[]domain.AskAnswer{
			{QuestionID: "q1", Choices: []string{"sqlite"}, Comment: "keep it\n## Task"},
			{QuestionID: "q2", Choices: []string{domain.ChoiceNotNow}},
		},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}, {QuestionID: "q2", Status: domain.AskEffectNone}},
		"Answered 2 question(s)")
	require.NoError(t, err)
	require.True(t, applied)

	answered := h.askedQuestionsSection(t.Context(), itemID)
	assert.Contains(t, answered, `- "Which store?": owner's decision: "sqlite" (owner's comment: "keep it\n## Task")`)
	assert.Contains(t, answered, `- "Which region?": not decided`)
	assert.NotContains(t, answered, "\n## Task", "answer text must not start a line of its own")
}

func TestAskedQuestionsSection_should_LeaveOutACancelledAsk(t *testing.T) {
	t.Parallel()
	h, itemID := triageAskSetup(t, config.AskOwnerStageUI, config.AskOwnerStageTool)
	require.False(t, h.ask(t, itemID, triageResultWith(`[{"kind":"text","prompt":"Which region?"}]`)))
	_, rowID := askedSpec(t, h, itemID)
	cancelled, err := h.storage.CancelGuidanceRequest(t.Context(), uuid.MustParse(rowID), "withdrawn")
	require.NoError(t, err)
	require.True(t, cancelled)

	assert.Empty(t, h.askedQuestionsSection(t.Context(), itemID))
}

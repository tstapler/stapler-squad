package guidancestore

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func testAsk(t *testing.T, itemID, title, prompt string) domain.CreateAskInput {
	t.Helper()
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: itemID, Title: title,
		Questions: []domain.AskQuestion{{ID: "q1", Kind: domain.AskKindSingle, Prompt: prompt, Options: []string{"a", "b"}}},
	})
	require.NoError(t, err)
	return domain.CreateAskInput{Spec: spec, SessionUUID: "sess-1", AskerSessionUUID: "sess-1"}
}

func legacyInput(itemID uuid.UUID, text string) domain.CreateGuidanceRequestInput {
	return domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeBacklogItem, ItemID: &itemID, QuestionText: text, QuestionType: domain.QuestionTypeShortAnswer,
	}
}

func answerQ1(choice string) ([]domain.AskAnswer, []domain.AskEffectResult) {
	return []domain.AskAnswer{{QuestionID: "q1", Choices: []string{choice}}},
		[]domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectNone}}
}

func TestCreateAsk_should_WriteOldReaderColumns_When_Created(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	item := createTestBacklogItemForGuidance(t, repo).String()

	got, created, err := repo.CreateAsk(context.Background(), testAsk(t, item, "Title", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, []any{"Title", domain.QuestionTypeShortAnswer, domain.QuestionSourceAgentMCP, domain.AskSpecVersion, domain.RequestScopeBacklogItem},
		[]any{got.QuestionText, got.QuestionType, got.Source, got.AskVersion, got.Scope})
	assert.NotEmpty(t, got.AskSpecHash)
	assert.Empty(t, got.LegacyQuestionText())
}

func TestCreateAsk_should_ReturnOpenRow_When_SameScopeAsksAnythingElse(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	first, _, err := repo.CreateAsk(ctx, testAsk(t, item, "One", "Pick?"))
	require.NoError(t, err)

	other := testAsk(t, item, "Two", "Another?")
	other.AskerSessionUUID = "sess-2"
	got, created, err := repo.CreateAsk(ctx, other)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.ID, got.ID)
	assert.Equal(t, "sess-1", got.AskerSessionUUID)

	other.AskerPolicy = domain.AskerTakesOver
	got, _, err = repo.CreateAsk(ctx, other)
	require.NoError(t, err)
	assert.Equal(t, "sess-2", got.AskerSessionUUID)
}

func TestCreateAsk_should_KeyOnSession_When_NoItem(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	first, _, err := repo.CreateAsk(ctx, testAsk(t, "", "One", "Pick?"))
	require.NoError(t, err)
	assert.Equal(t, domain.RequestScopeSession, first.Scope)
	assert.Equal(t, "sess-1", first.SessionUUID)

	same, created, err := repo.CreateAsk(ctx, testAsk(t, "", "Two", "Another?"))
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.ID, same.ID)

	elsewhere := testAsk(t, "", "One", "Pick?")
	elsewhere.SessionUUID = "sess-2"
	_, created, err = repo.CreateAsk(ctx, elsewhere)
	require.NoError(t, err)
	assert.True(t, created)

	none := testAsk(t, "", "One", "Pick?")
	none.SessionUUID = ""
	_, _, err = repo.CreateAsk(ctx, none)
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
}

func TestCreateAsk_should_CreateOneRow_When_SubmittedConcurrently(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	item := createTestBacklogItemForGuidance(t, repo).String()
	var announced, created atomic.Int32
	repo.SetGuidanceCreatedHook(func(context.Context, *domain.GuidanceRequestData) { announced.Add(1) })
	in := testAsk(t, item, "One", "Pick?")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, isNew, err := repo.CreateAsk(context.Background(), in)
			assert.NoError(t, err)
			if isNew {
				created.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, created.Load())
	assert.EqualValues(t, 1, announced.Load())
}

func TestGuidanceStore_should_KeepLegacyAndAskRowsApart_When_TextMatches(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	itemID := createTestBacklogItemForGuidance(t, repo)

	ask, _, err := repo.CreateAsk(ctx, testAsk(t, itemID.String(), "Same text", "Pick?"))
	require.NoError(t, err)
	legacy, err := repo.CreateGuidanceRequest(ctx, legacyInput(itemID, "Same text"))
	require.NoError(t, err)
	assert.NotEqual(t, ask.ID, legacy.ID, "legacy match must exclude ask rows")
	assert.Zero(t, legacy.AskVersion)

	again, created, err := repo.CreateAsk(ctx, testAsk(t, itemID.String(), "Same text", "Pick?"))
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, ask.ID, again.ID, "ask coalescing must exclude legacy rows")
}

func TestGuidanceStore_should_NotCountAskRows_When_CappingLegacyRows(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	itemID := createTestBacklogItemForGuidance(t, repo)
	_, _, err := repo.CreateAsk(ctx, testAsk(t, itemID.String(), "Ask", "Pick?"))
	require.NoError(t, err)

	first := legacyInput(itemID, "one")
	first.Cap = 1
	_, err = repo.CreateGuidanceRequest(ctx, first)
	require.NoError(t, err)
	second := legacyInput(itemID, "two")
	second.Cap = 1
	_, err = repo.CreateGuidanceRequest(ctx, second)
	require.ErrorIs(t, err, domain.ErrPendingCapExceeded)
}

func TestCreateAsk_should_Succeed_When_LegacyRowsAreAtCap(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	itemID := createTestBacklogItemForGuidance(t, repo)
	for _, text := range []string{"1", "2", "3", "4"} {
		_, err := repo.CreateGuidanceRequest(ctx, legacyInput(itemID, text))
		require.NoError(t, err)
	}
	_, created, err := repo.CreateAsk(ctx, testAsk(t, itemID.String(), "Ask", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
}

func TestAnswerAsk_should_ApplyOnce_When_SubmittedConcurrently(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	row, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	id := uuid.MustParse(row.ID)

	var applied atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			choice := []string{"a", "b"}[i%2]
			answers, effects := answerQ1(choice)
			ok, err := repo.AnswerAsk(ctx, id, answers, effects, "chose "+choice)
			assert.NoError(t, err)
			if ok {
				applied.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, applied.Load())

	got, err := repo.GetGuidanceRequest(ctx, id)
	require.NoError(t, err)
	choice := got.Answer[len("chose "):]
	assert.JSONEq(t, `[{"question_id":"q1","choices":["`+choice+`"]}]`, got.AskAnswersJSON, "columns must come from one writer")
}

func TestAnswerAsk_should_Refuse_When_RowOrAnswersAreWrong(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	itemID := createTestBacklogItemForGuidance(t, repo)
	row, _, err := repo.CreateAsk(ctx, testAsk(t, itemID.String(), "Ask", "Pick?"))
	require.NoError(t, err)
	id := uuid.MustParse(row.ID)
	answers, effects := answerQ1("a")

	bad, _ := answerQ1("zzz")
	_, err = repo.AnswerAsk(ctx, id, bad, effects, "s")
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
	_, err = repo.AnswerAsk(ctx, id, answers, nil, "s")
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
	_, err = repo.AnswerAsk(ctx, id, answers, []domain.AskEffectResult{{QuestionID: "q1", Status: "done"}}, "s")
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
	_, err = repo.AnswerAsk(ctx, id, answers, effects, " ")
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
	_, err = repo.AnswerAsk(ctx, uuid.New(), answers, effects, "s")
	require.ErrorIs(t, err, domain.ErrNotFound)
	legacy, err := repo.CreateGuidanceRequest(ctx, legacyInput(itemID, "old"))
	require.NoError(t, err)
	_, err = repo.AnswerAsk(ctx, uuid.MustParse(legacy.ID), answers, effects, "s")
	require.ErrorIs(t, err, domain.ErrInvalidAsk)

	_, err = repo.CancelGuidanceRequest(ctx, id, "test")
	require.NoError(t, err)
	ok, err := repo.AnswerAsk(ctx, id, answers, effects, "s")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestCreateAsk_should_RejectQuestion_When_AlreadyAnsweredOnItem(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	row, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	answers, effects := answerQ1("a")
	_, err = repo.AnswerAsk(ctx, uuid.MustParse(row.ID), answers, effects, "chose a")
	require.NoError(t, err)

	_, _, err = repo.CreateAsk(ctx, testAsk(t, item, "New title", "  pick? "))
	require.ErrorIs(t, err, domain.ErrAskAlreadyAnswered)
	_, created, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Something else?"))
	require.NoError(t, err)
	assert.True(t, created)
}

func TestAskEffects_should_LeavePendingList_When_Finished(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	row, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	id := uuid.MustParse(row.ID)
	answers, _ := answerQ1("a")
	_, err = repo.AnswerAsk(ctx, id, answers, []domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectPending}}, "chose a")
	require.NoError(t, err)

	pending, err := repo.ListAsksWithPendingEffects(ctx)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	done := []domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectRefused, Reason: `"status":"pending"`}}
	ok, err := repo.SetAskEffects(ctx, id, pending[0].AskEffectsJSON, done)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = repo.SetAskEffects(ctx, id, pending[0].AskEffectsJSON, done)
	require.NoError(t, err)
	assert.False(t, ok, "a stale writer must not overwrite")

	pending, err = repo.ListAsksWithPendingEffects(ctx)
	require.NoError(t, err)
	assert.Empty(t, pending)
}

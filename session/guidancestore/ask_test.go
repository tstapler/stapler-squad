package guidancestore

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/internal/entdbtest"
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

	pending, err := repo.ListUnfinishedAsks(ctx)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	done := []domain.AskEffectResult{{QuestionID: "q1", Status: domain.AskEffectRefused, Reason: `"status":"pending"`}}
	ok, err := repo.SetAskEffects(ctx, id, pending[0].AskEffectsJSON, done)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = repo.SetAskEffects(ctx, id, pending[0].AskEffectsJSON, done)
	require.NoError(t, err)
	assert.False(t, ok, "a stale writer must not overwrite")

	require.NoError(t, repo.MarkAskFollowedUp(ctx, id))
	pending, err = repo.ListUnfinishedAsks(ctx)
	require.NoError(t, err)
	assert.Empty(t, pending)
}

// answeredWith creates an ask on item and answers q1 with choice and effect status.
func answeredWith(t *testing.T, repo *Repo, item, choice string, status domain.AskEffectStatus) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	row, created, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	require.True(t, created)
	id := uuid.MustParse(row.ID)
	answers, _ := answerQ1(choice)
	ok, err := repo.AnswerAsk(ctx, id, answers, []domain.AskEffectResult{{QuestionID: "q1", Status: status}}, "chose "+choice)
	require.NoError(t, err)
	require.True(t, ok)
	return id
}

func TestCreateAsk_should_AllowReask_When_EffectWasRefused(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	item := createTestBacklogItemForGuidance(t, repo).String()
	answeredWith(t, repo, item, "a", domain.AskEffectRefused)

	_, created, err := repo.CreateAsk(context.Background(), testAsk(t, item, "Again", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
}

func TestCreateAsk_should_VetoOnlyUnrefusedQuestions_When_OneEffectOfABatchWasRefused(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	ask := func(ids ...string) (domain.CreateAskInput, []domain.AskAnswer) {
		qs := make([]domain.AskQuestion, 0, len(ids))
		answers := make([]domain.AskAnswer, 0, len(ids))
		for _, id := range ids {
			qs = append(qs, domain.AskQuestion{ID: id, Kind: domain.AskKindText, Prompt: id + "?"})
			answers = append(answers, domain.AskAnswer{QuestionID: id, Text: "yes"})
		}
		spec, err := domain.NewAskSpec(domain.AskSpec{ItemID: item, Title: "Batch", Questions: qs})
		require.NoError(t, err)
		return domain.CreateAskInput{Spec: spec}, answers
	}
	in, answers := ask("kept", "failed")
	row, _, err := repo.CreateAsk(ctx, in)
	require.NoError(t, err)
	_, err = repo.AnswerAsk(ctx, uuid.MustParse(row.ID), answers, []domain.AskEffectResult{
		{QuestionID: "kept", Status: domain.AskEffectApplied},
		{QuestionID: "failed", Status: domain.AskEffectRefused},
	}, "done")
	require.NoError(t, err)

	in, _ = ask("kept")
	_, _, err = repo.CreateAsk(ctx, in)
	require.ErrorIs(t, err, domain.ErrAskAlreadyAnswered)
	in, _ = ask("failed")
	_, created, err := repo.CreateAsk(ctx, in)
	require.NoError(t, err)
	assert.True(t, created)
}

func TestCreateAsk_should_KeepVetoing_When_StoredEffectsAreUnreadable(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	id := answeredWith(t, repo, item, "a", domain.AskEffectRefused)
	require.NoError(t, repo.client.GuidanceRequest.UpdateOneID(id).SetAskEffectsJSON("{broken").Exec(ctx))

	_, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Again", "Pick?"))
	require.ErrorIs(t, err, domain.ErrAskAlreadyAnswered)
}

// Documents current behaviour: "not now" still counts as answered.
func TestCreateAsk_should_RejectQuestion_When_AnsweredNotNow(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	item := createTestBacklogItemForGuidance(t, repo).String()
	answeredWith(t, repo, item, domain.ChoiceNotNow, domain.AskEffectNone)

	_, _, err := repo.CreateAsk(context.Background(), testAsk(t, item, "Again", "Pick?"))
	require.ErrorIs(t, err, domain.ErrAskAlreadyAnswered)
}

func TestCreateAsk_should_SkipAnsweredRow_When_ItsSpecIsUnreadable(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	id := answeredWith(t, repo, item, "a", domain.AskEffectNone)
	require.NoError(t, repo.client.GuidanceRequest.UpdateOneID(id).SetAskSpecJSON("{broken").Exec(ctx))

	_, created, err := repo.CreateAsk(ctx, testAsk(t, item, "Again", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
}

func TestCreateAsk_should_NotReuseOrVeto_When_AskWasCancelled(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	first, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	_, err = repo.CancelGuidanceRequest(ctx, uuid.MustParse(first.ID), "test")
	require.NoError(t, err)

	second, created, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
	assert.NotEqual(t, first.ID, second.ID)

	// A row both answered and cancelled reads as cancelled, so it must not veto.
	require.NoError(t, repo.client.GuidanceRequest.UpdateOneID(uuid.MustParse(second.ID)).
		SetAnsweredAt(time.Now()).SetCancelledAt(time.Now()).Exec(ctx))
	_, created, err = repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
}

func waiveSpec(t *testing.T, item string) domain.AskSpec {
	t.Helper()
	criterion := 0
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: item, Title: "Waive?",
		Questions: []domain.AskQuestion{{ID: "q1", Kind: domain.AskKindWaiveCriterion, Prompt: "Waive it?", Criterion: &criterion}},
	})
	require.NoError(t, err)
	return spec
}

func withWaiveTarget(t *testing.T, spec domain.AskSpec, itemID, hash string) domain.AskSpec {
	t.Helper()
	criterion := 0
	out, err := spec.WithTargets(map[string]domain.AskTarget{"q1": {ItemID: itemID, Criterion: &criterion, Hash: hash}})
	require.NoError(t, err)
	return out
}

func TestCreateAsk_should_RequireTarget_When_KindHasServerChoices(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	spec := waiveSpec(t, item)

	_, _, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: spec})
	require.ErrorIs(t, err, domain.ErrInvalidAsk)

	_, created, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: withWaiveTarget(t, spec, item, "h1")})
	require.NoError(t, err)
	assert.True(t, created)
}

func TestCreateAsk_should_AllowReask_When_TargetHashChanged(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	spec := waiveSpec(t, item)
	row, _, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: withWaiveTarget(t, spec, item, "h1")})
	require.NoError(t, err)
	answers, effects := answerQ1(domain.ChoiceKeep)
	_, err = repo.AnswerAsk(ctx, uuid.MustParse(row.ID), answers, effects, "kept")
	require.NoError(t, err)

	_, _, err = repo.CreateAsk(ctx, domain.CreateAskInput{Spec: withWaiveTarget(t, spec, item, "h1")})
	require.ErrorIs(t, err, domain.ErrAskAlreadyAnswered)
	_, created, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: withWaiveTarget(t, spec, item, "h2")})
	require.NoError(t, err)
	assert.True(t, created)
}

func TestCreateAsk_should_Refuse_When_SpecIsUnbuiltOrItemIDInvalid(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()

	_, _, err := repo.CreateAsk(ctx, domain.CreateAskInput{SessionUUID: "sess-1"})
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
	_, _, err = repo.CreateAsk(ctx, testAsk(t, "not-a-uuid", "Ask", "Pick?"))
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
}

func TestCreateAsk_should_HashTheSame_When_ItemIDSpellingDiffers(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	item := createTestBacklogItemForGuidance(t, repo).String()
	upper := strings.ToUpper(item)
	lowerSpec := withWaiveTarget(t, waiveSpec(t, item), item, "h1")
	upperSpec := withWaiveTarget(t, waiveSpec(t, upper), upper, "h1")

	lowerHash, err := lowerSpec.Hash()
	require.NoError(t, err)
	upperHash, err := upperSpec.Hash()
	require.NoError(t, err)
	assert.Equal(t, lowerHash, upperHash)
	assert.Equal(t, lowerSpec.Questions[0].Hash(), upperSpec.Questions[0].Hash())
	// A target spelled differently from the spec still matches it.
	mixed := withWaiveTarget(t, waiveSpec(t, item), upper, "h1")
	assert.Equal(t, lowerSpec.Questions[0].Hash(), mixed.Questions[0].Hash())

	got, _, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: upperSpec})
	require.NoError(t, err)
	assert.Equal(t, lowerHash, got.AskSpecHash)
}

func TestAsk_should_RepublishItemAndHoldAnnouncement_When_CreatedAndAnswered(t *testing.T) {
	t.Parallel()
	var republished, announced int
	repo := New(entdbtest.NewClient(t), func(context.Context, *ent.BacklogItem) { republished++ })
	repo.SetGuidanceCreatedHook(func(context.Context, *domain.GuidanceRequestData) { announced++ })
	ctx := context.Background()
	in := testAsk(t, createTestBacklogItemForGuidance(t, repo).String(), "Ask", "Pick?")
	var held func()
	in.HoldAnnouncement = func(announce func()) { held = announce }

	row, _, err := repo.CreateAsk(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, 1, republished)
	assert.Zero(t, announced, "a held announcement must wait for the caller")
	require.NotNil(t, held)
	held()
	assert.Equal(t, 1, announced)

	answers, effects := answerQ1("a")
	_, err = repo.AnswerAsk(ctx, uuid.MustParse(row.ID), answers, effects, "chose a")
	require.NoError(t, err)
	assert.Equal(t, 2, republished)
}

// onFirstWrite runs fn inside the next guidance write, after its caller has read the row.
func onFirstWrite(repo *Repo, fn func(ctx context.Context)) {
	var fired atomic.Bool // not sync.Once: fn's own write re-enters the hook
	repo.client.GuidanceRequest.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fired.CompareAndSwap(false, true) {
				fn(ctx)
			}
			return next.Mutate(ctx, m)
		})
	})
}

func TestAnswerAsk_should_NotApply_When_RowSettlesBetweenReadAndWrite(t *testing.T) {
	t.Parallel()
	answers, effects := answerQ1("a")
	for name, settle := range map[string]func(context.Context, *testing.T, *Repo, uuid.UUID){
		"cancelled": func(ctx context.Context, t *testing.T, repo *Repo, id uuid.UUID) {
			_, err := repo.CancelGuidanceRequest(ctx, id, "raced")
			assert.NoError(t, err)
		},
		"answered": func(ctx context.Context, t *testing.T, repo *Repo, id uuid.UUID) {
			ok, err := repo.AnswerAsk(ctx, id, answers, effects, "first")
			assert.NoError(t, err)
			assert.True(t, ok)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newTestRepo(t)
			ctx := context.Background()
			item := createTestBacklogItemForGuidance(t, repo).String()
			row, _, err := repo.CreateAsk(ctx, testAsk(t, item, "Ask", "Pick?"))
			require.NoError(t, err)
			id := uuid.MustParse(row.ID)
			onFirstWrite(repo, func(ctx context.Context) { settle(ctx, t, repo, id) })

			ok, err := repo.AnswerAsk(ctx, id, answers, effects, "second")
			require.NoError(t, err)
			assert.False(t, ok)
			got, err := repo.GetGuidanceRequest(ctx, id)
			require.NoError(t, err)
			assert.NotEqual(t, "second", got.Answer)
		})
	}
}

func TestAskEffects_should_Refuse_When_TheyDoNotMatchTheQuestions(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	spec, err := domain.NewAskSpec(domain.AskSpec{Title: "Two", Questions: []domain.AskQuestion{
		{ID: "q1", Kind: domain.AskKindText, Prompt: "one?"},
		{ID: "q2", Kind: domain.AskKindText, Prompt: "two?"},
	}})
	require.NoError(t, err)
	row, _, err := repo.CreateAsk(ctx, domain.CreateAskInput{Spec: spec, SessionUUID: "sess-1"})
	require.NoError(t, err)
	id := uuid.MustParse(row.ID)
	answers := []domain.AskAnswer{{QuestionID: "q2", Text: "b"}, {QuestionID: "q1", Text: "a"}}
	none := func(ids ...string) []domain.AskEffectResult {
		out := make([]domain.AskEffectResult, 0, len(ids))
		for _, q := range ids {
			out = append(out, domain.AskEffectResult{QuestionID: q, Status: domain.AskEffectNone})
		}
		return out
	}

	for _, bad := range [][]domain.AskEffectResult{none("q2", "q1"), none("q1", "q2", "q2")} {
		_, err = repo.AnswerAsk(ctx, id, answers, bad, "s")
		require.ErrorIs(t, err, domain.ErrInvalidAsk)
	}
	ok, err := repo.AnswerAsk(ctx, id, answers, none("q1", "q2"), "s")
	require.NoError(t, err)
	require.True(t, ok)
	got, err := repo.GetGuidanceRequest(ctx, id)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"question_id":"q1","text":"a"},{"question_id":"q2","text":"b"}]`, got.AskAnswersJSON, "stored in question order")
	_, err = repo.SetAskEffects(ctx, id, got.AskEffectsJSON, none("q2", "q1"))
	require.ErrorIs(t, err, domain.ErrInvalidAsk)
}

func TestCreateAsk_should_NotVeto_When_QuestionWasAnsweredOnAnotherItem(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	answeredWith(t, repo, createTestBacklogItemForGuidance(t, repo).String(), "a", domain.AskEffectNone)

	other := createTestBacklogItemForGuidance(t, repo).String()
	_, created, err := repo.CreateAsk(context.Background(), testAsk(t, other, "Ask", "Pick?"))
	require.NoError(t, err)
	assert.True(t, created)
}

package guidance

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// fakeAskBacklog records the effects asked of the backlog service.
type fakeAskBacklog struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (f *fakeAskBacklog) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.err
}

func (f *fakeAskBacklog) made() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeAskBacklog) ApprovePlan(_ context.Context, r *connect.Request[sessionv1.ApprovePlanRequest]) (*connect.Response[sessionv1.ApprovePlanResponse], error) {
	return nil, f.record("approve " + r.Msg.GetItemId())
}

func (f *fakeAskBacklog) RejectPlan(_ context.Context, r *connect.Request[sessionv1.RejectPlanRequest]) (*connect.Response[sessionv1.RejectPlanResponse], error) {
	return nil, f.record("reject " + r.Msg.GetReason())
}

func (f *fakeAskBacklog) ArchiveBacklogItem(_ context.Context, r *connect.Request[sessionv1.ArchiveBacklogItemRequest]) (*connect.Response[sessionv1.ArchiveBacklogItemResponse], error) {
	return nil, f.record("archive " + r.Msg.GetItemId())
}

func (f *fakeAskBacklog) SpawnSessionFromItem(_ context.Context, r *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error) {
	return nil, f.record("spawn " + r.Msg.GetItemId())
}

type askRig struct {
	t       *testing.T
	storage *session.Storage
	svc     *GuidanceRequestService
	backlog *fakeAskBacklog
	item    *backlogdto.BacklogItemData
	planDir string
}

const askCriterion = "Works on a real device"

func newAskRig(t *testing.T) *askRig {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	planDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(planDir, domain.PlanHashRequiredFile), []byte("plan v1"), 0o600))
	criteria, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: askCriterion, Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{
		Title: "i", Status: string(domain.BacklogStatusReview), AcceptanceCriteria: criteria, PlanArtifactsPath: planDir,
	})
	require.NoError(t, err)
	backlog := &fakeAskBacklog{}
	svc := NewGuidanceRequestService(storage, nil, nil)
	svc.SetAskBacklog(backlog)
	svc.SetEffectsGate(func() bool { return true })
	return &askRig{t: t, storage: storage, svc: svc, backlog: backlog, item: item, planDir: planDir}
}

func (r *askRig) target(q domain.AskQuestion) domain.AskTarget {
	r.t.Helper()
	out := domain.AskTarget{ItemID: r.item.ID, Criterion: q.Criterion}
	switch q.Kind {
	case domain.AskKindWaiveCriterion:
		out.Hash = domain.CriterionTextHash(askCriterion)
	case domain.AskKindPlanReview:
		hash, err := domain.PlanContentHash(os.DirFS(r.planDir))
		require.NoError(r.t, err)
		out.Hash = hash
	default:
		out.Hash = domain.ItemStatusHash(r.item.Status)
	}
	return out
}

func (r *askRig) ask(questions ...domain.AskQuestion) string {
	r.t.Helper()
	spec, err := domain.NewAskSpec(domain.AskSpec{ItemID: r.item.ID, Title: "Decide", Questions: questions})
	require.NoError(r.t, err)
	targets := map[string]domain.AskTarget{}
	for _, q := range spec.Questions {
		if q.Kind.HasServerChoices() {
			targets[q.ID] = r.target(q)
		}
	}
	spec, err = spec.WithTargets(targets)
	require.NoError(r.t, err)
	row, _, err := r.storage.CreateAsk(context.Background(), domain.CreateAskInput{Spec: spec, AskerSessionUUID: "asker"})
	require.NoError(r.t, err)
	return row.ID
}

func ownerCtx() context.Context { return middleware.ContextWithOwnerSession(context.Background()) }

func pick(id, choice string) *sessionv1.AskAnswer {
	return &sessionv1.AskAnswer{QuestionId: id, Choices: []string{choice}}
}

func (r *askRig) submit(ctx context.Context, id string, answers ...*sessionv1.AskAnswer) (*sessionv1.SubmitAskResponse, error) {
	resp, err := r.svc.SubmitAsk(ctx, connect.NewRequest(&sessionv1.SubmitAskRequest{Id: id, Answers: answers}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func (r *askRig) criterion() domain.AcCriterion {
	r.t.Helper()
	item, err := r.storage.GetBacklogItem(context.Background(), r.item.ID)
	require.NoError(r.t, err)
	criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	require.NoError(r.t, err)
	return criteria[0]
}

func waiveQ() domain.AskQuestion {
	n := 0
	return domain.AskQuestion{ID: "w", Kind: domain.AskKindWaiveCriterion, Prompt: "Waive the device run?", Criterion: &n}
}

func planQ() domain.AskQuestion {
	return domain.AskQuestion{ID: "p", Kind: domain.AskKindPlanReview, Prompt: "Approve the plan?"}
}

func dispositionQ() domain.AskQuestion {
	return domain.AskQuestion{ID: "d", Kind: domain.AskKindItemDisposition, Prompt: "Close or retry?"}
}

func statuses(results []*sessionv1.AskEffectResult) []string {
	out := make([]string, len(results))
	for i, r := range results {
		out[i] = r.GetQuestionId() + "=" + r.GetStatus()
	}
	return out
}

func TestSubmitAsk_should_ApplyEachChoice_When_TargetsAreCurrent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		q     domain.AskQuestion
		a     *sessionv1.AskAnswer
		check func(*askRig)
	}{
		{"waive", waiveQ(), pick("w", domain.ChoiceWaive), func(r *askRig) {
			assert.Equal(t, domain.AcStatusWaived, r.criterion().Status)
		}},
		{"keep", waiveQ(), pick("w", domain.ChoiceKeep), func(r *askRig) {
			assert.Equal(t, domain.AcStatusPending, r.criterion().Status)
			assert.Equal(t, domain.CriterionTextHash(askCriterion), r.criterion().OwnerKeptTextHash)
		}},
		{"approve", planQ(), pick("p", domain.ChoiceApprove), func(r *askRig) {
			assert.Equal(t, []string{"approve " + r.item.ID}, r.backlog.made())
		}},
		{"revise", planQ(), &sessionv1.AskAnswer{QuestionId: "p", Choices: []string{domain.ChoiceRevise}, Comment: "add a rollback"}, func(r *askRig) {
			assert.Equal(t, []string{"reject add a rollback"}, r.backlog.made())
		}},
		{"close", dispositionQ(), pick("d", domain.ChoiceClose), func(r *askRig) {
			assert.Equal(t, []string{"archive " + r.item.ID}, r.backlog.made())
		}},
		{"retry", dispositionQ(), pick("d", domain.ChoiceRetry), func(r *askRig) {
			assert.Equal(t, []string{"spawn " + r.item.ID}, r.backlog.made())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newAskRig(t)
			id := r.ask(tc.q)

			resp, err := r.submit(ownerCtx(), id, tc.a)

			require.NoError(t, err)
			assert.True(t, resp.GetApplied())
			assert.Equal(t, []string{tc.q.ID + "=applied"}, statuses(resp.GetResults()))
			tc.check(r)
		})
	}
}

func TestSubmitAsk_should_RefuseTheEffect_When_TargetWentStale(t *testing.T) {
	t.Parallel()
	edit := func(r *askRig, update backlogdto.BacklogItemUpdate) {
		_, err := r.storage.UpdateBacklogItem(context.Background(), r.item.ID, update, nil)
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		name   string
		q      domain.AskQuestion
		choice string
		change func(*askRig)
	}{
		{"criterion text", waiveQ(), domain.ChoiceWaive, func(r *askRig) {
			changed, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "something else", Status: domain.AcStatusPending}})
			require.NoError(t, err)
			edit(r, backlogdto.BacklogItemUpdate{AcceptanceCriteria: &changed})
		}},
		{"plan content", planQ(), domain.ChoiceApprove, func(r *askRig) {
			require.NoError(t, os.WriteFile(filepath.Join(r.planDir, domain.PlanHashRequiredFile), []byte("plan v2"), 0o600))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newAskRig(t)
			id := r.ask(tc.q)
			tc.change(r)

			resp, err := r.submit(ownerCtx(), id, pick(tc.q.ID, tc.choice))

			require.NoError(t, err)
			require.Len(t, resp.GetResults(), 1)
			assert.Equal(t, string(domain.AskEffectRefused), resp.GetResults()[0].GetStatus())
			assert.Contains(t, resp.GetResults()[0].GetReason(), "ask me again")
			assert.Empty(t, r.backlog.made())
			assert.NotEqual(t, domain.AcStatusWaived, r.criterion().Status)
		})
	}
}

func TestSubmitAsk_should_RefuseDisposition_When_ItemStatusChanged(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	asked := *r.item
	r.item.Status = string(domain.BacklogStatusInProgress) // the status the question is about
	id := r.ask(dispositionQ())
	r.item = &asked

	resp, err := r.submit(ownerCtx(), id, pick("d", domain.ChoiceClose))

	require.NoError(t, err)
	assert.Equal(t, []string{"d=refused"}, statuses(resp.GetResults()))
	assert.Contains(t, resp.GetResults()[0].GetReason(), "ask me again")
	assert.Empty(t, r.backlog.made())
}

func TestFinishPendingAskEffects_should_ApplyThem_When_ProcessDiedAfterTheAnswer(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	id := r.ask(waiveQ(), dispositionQ())
	// The crash: answers and pending effects are stored, nothing ran.
	applied, err := r.storage.AnswerAsk(context.Background(), uuid.MustParse(id),
		[]domain.AskAnswer{{QuestionID: "w", Choices: []string{domain.ChoiceWaive}}, {QuestionID: "d", Choices: []string{domain.ChoiceRetry}}},
		[]domain.AskEffectResult{{QuestionID: "w", Status: domain.AskEffectPending}, {QuestionID: "d", Status: domain.AskEffectPending}},
		"Answered")
	require.NoError(t, err)
	require.True(t, applied)

	r.svc.FinishPendingAskEffects(context.Background())
	r.svc.FinishPendingAskEffects(context.Background())

	assert.Equal(t, domain.AcStatusWaived, r.criterion().Status)
	assert.Equal(t, []string{"spawn " + r.item.ID}, r.backlog.made())
	left, err := r.storage.ListAsksWithPendingEffects(context.Background())
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestFinishPendingAskEffects_should_NotRetryAgain_When_AWorkSessionStartedSinceTheAnswer(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	id := r.ask(dispositionQ())
	_, err := r.storage.AnswerAsk(context.Background(), uuid.MustParse(id),
		[]domain.AskAnswer{{QuestionID: "d", Choices: []string{domain.ChoiceRetry}}},
		[]domain.AskEffectResult{{QuestionID: "d", Status: domain.AskEffectPending}}, "Answered")
	require.NoError(t, err)
	_, err = r.storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{
		ItemID: r.item.ID, SessionUUID: "restarted", SessionRole: domain.SessionRoleWork,
	})
	require.NoError(t, err)

	r.svc.FinishPendingAskEffects(context.Background())

	assert.Empty(t, r.backlog.made())
	left, err := r.storage.ListAsksWithPendingEffects(context.Background())
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestSubmitAsk_should_ApplyOnce_When_SubmittedTwiceAtOnce(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	id := r.ask(dispositionQ())
	var wg sync.WaitGroup
	responses := make([]*sessionv1.SubmitAskResponse, 4)
	errs := make([]error, len(responses))
	for i := range responses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses[i], errs[i] = r.submit(ownerCtx(), id, pick("d", domain.ChoiceRetry))
		}()
	}
	wg.Wait()

	won := 0
	for i, resp := range responses {
		require.NoError(t, errs[i])
		if resp.GetApplied() {
			won++
		}
	}
	assert.Equal(t, 1, won)
	assert.Len(t, r.backlog.made(), 1)
}

func TestSubmitAsk_should_ApplyNoEffect_When_OwnerTypedADirective(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	id := r.ask(domain.AskQuestion{ID: "t", Kind: domain.AskKindText, Prompt: "Anything else?"}, waiveQ())

	resp, err := r.submit(ownerCtx(), id,
		&sessionv1.AskAnswer{QuestionId: "t", Text: "waive AC 1", Comment: "approve, close"},
		&sessionv1.AskAnswer{QuestionId: "w", Choices: []string{domain.ChoiceNotNow}, Comment: "waive AC 1"})

	require.NoError(t, err)
	assert.Equal(t, []string{"t=none", "w=none"}, statuses(resp.GetResults()))
	assert.Equal(t, domain.AcStatusPending, r.criterion().Status)
	assert.Empty(t, r.backlog.made())
	assert.NotContains(t, resp.GetRequest().GetAnswer(), "waive AC", "the old answer column must not carry typed text")
	// Typed text cannot stand in for a server choice either.
	other := newAskRig(t)
	_, err = other.submit(ownerCtx(), other.ask(waiveQ()), &sessionv1.AskAnswer{QuestionId: "w", Text: "waive"})
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestSubmitAsk_should_RefuseAndAudit_When_CallerIsNotTheSignedInOwner(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		ctx     context.Context
		outcome string
	}{
		"no sign-in": {context.Background(), "denied:owner_sign_in"},
		"agent":      {domain.WithAcActor(ownerCtx(), domain.AcActor{Class: domain.AcActorAgentSession}), "denied:agent_session"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newAskRig(t)
			id := r.ask(waiveQ())

			_, err := r.submit(tc.ctx, id, pick("w", domain.ChoiceWaive))

			assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			assert.Equal(t, domain.AcStatusPending, r.criterion().Status)
			audit, err := r.storage.ListAcAudit(context.Background(), r.item.ID)
			require.NoError(t, err)
			require.Len(t, audit, 1)
			assert.Equal(t, tc.outcome, audit[0].Outcome)
		})
	}
}

func TestSubmitAsk_should_RefuseEffects_When_TheEffectsStageIsOff(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	r.svc.SetEffectsGate(func() bool { return false })
	id := r.ask(waiveQ())

	resp, err := r.submit(ownerCtx(), id, pick("w", domain.ChoiceWaive))

	require.NoError(t, err)
	assert.Equal(t, []string{"w=refused"}, statuses(resp.GetResults()))
	assert.Equal(t, domain.AcStatusPending, r.criterion().Status)
}

func TestSubmitAsk_should_ResumeTriage_Unless_TheAnswerMovedTheItemOn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		q       domain.AskQuestion
		choice  string
		movesOn bool
	}{
		"keep":    {waiveQ(), domain.ChoiceKeep, false},
		"approve": {planQ(), domain.ChoiceApprove, true},
		"retry":   {dispositionQ(), domain.ChoiceRetry, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newAskRig(t)
			triage := &fakeTriageRespawner{}
			r.svc.triageRespawner = triage
			id := r.ask(tc.q)

			_, err := r.submit(ownerCtx(), id, pick(tc.q.ID, tc.choice))
			require.NoError(t, err)

			row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
			require.NoError(t, err)
			assert.Equal(t, tc.movesOn, movedItemOn(row))
			require.Eventually(t, func() bool {
				notes, err := r.storage.ListActivityNotesForItem(context.Background(), r.item.ID)
				return err == nil && len(notes) == 1
			}, 10*time.Second, 5*time.Millisecond, "the answers are not on the item's activity log")
			if !tc.movesOn {
				require.Eventually(t, func() bool { return len(triage.called()) == 1 }, 10*time.Second, 5*time.Millisecond)
			}
		})
	}
}

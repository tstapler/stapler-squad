package guidance

import (
	"context"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"

	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/launch"
)

func createPeerRequest(t *testing.T, storage *session.Storage, asker, answerer string) *domain.GuidanceRequestData {
	t.Helper()
	req, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: asker, QuestionText: "How do I run the linter?",
		QuestionType: domain.QuestionTypeShortAnswer, Source: domain.QuestionSourcePeer, AskerSessionUUID: asker,
		AnswererKind: domain.AnswererKindSession, AnswererSessionUUID: answerer,
	})
	require.NoError(t, err)
	row, err := storage.CreateMirroredGuidanceRequest(context.Background(), req, 3)
	require.NoError(t, err)
	return row
}

func TestAnswerAs_should_AuthorizeOnlyTheNamedSessionOrTheHuman(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewGuidanceRequestService(storage, nil, nil)
	ctx := context.Background()
	peer := createPeerRequest(t, storage, "asker-a", "peer-b")
	human, err := storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeSession, SessionUUID: "asker-a", QuestionText: "ok?", QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)

	tests := []struct {
		name string
		id   string
		who  Answerer
		ok   bool
	}{
		{"another session on a peer row", peer.ID, SessionAnswerer("peer-c"), false},
		{"the asker on its own peer row", peer.ID, SessionAnswerer("asker-a"), false},
		{"an empty session id", peer.ID, SessionAnswerer(""), false},
		{"a session on a human-addressed row", human.ID, SessionAnswerer("peer-b"), false},
		{"the zero value", peer.ID, Answerer{}, false},
		{"the named session", peer.ID, SessionAnswerer("peer-b"), true},
		{"the operator on a peer row", createPeerRequest(t, storage, "asker-a", "peer-d").ID, HumanAnswerer(), true},
		{"the operator on a human row", human.ID, HumanAnswerer(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, applied, err := svc.AnswerAs(ctx, tt.id, "answer", tt.who)
			if !tt.ok {
				require.ErrorIs(t, err, domain.ErrAnswererForbidden)
				assert.False(t, applied)
				return
			}
			require.NoError(t, err)
			assert.True(t, applied)
			assert.Equal(t, "answer", data.Answer)
		})
	}
	row, err := storage.GetGuidanceRequest(ctx, uuid.MustParse(peer.ID))
	require.NoError(t, err)
	assert.Equal(t, "answer", row.Answer, "the forbidden attempts changed nothing; only peer-b's answer landed")
}

func TestAnswerAs_should_SkipTheHumanNotification_When_RowIsAPeerRequest(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(10)
	svc := NewGuidanceRequestService(storage, &busNotifier{bus}, nil)
	ctx := context.Background()
	peer := createPeerRequest(t, storage, "asker-a", "peer-b")
	var heard []string
	svc.SetAnswerListener(func(_ context.Context, id string) { heard = append(heard, id) })
	ch, subID := bus.Subscribe(ctx)
	defer bus.Unsubscribe(subID)

	_, applied, err := svc.AnswerAs(ctx, peer.ID, "use approach 2", SessionAnswerer("peer-b"))

	require.NoError(t, err)
	require.True(t, applied)
	select {
	case ev := <-ch:
		t.Fatalf("a peer answer must not raise a human-guidance notification, got %+v", ev)
	default:
	}
	assert.Equal(t, []string{peer.ID}, heard, "the asker is reached through the answer listener's wake instead")
}

func TestAnswerAs_should_Refuse_When_RowIsABatchedAsk(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	ctx := context.Background()
	row, err := storage.GetEntClient().GuidanceRequest.Create().
		SetScope(string(domain.RequestScopeStandalone)).SetQuestionText("t").
		SetQuestionType(string(domain.QuestionTypeShortAnswer)).SetAskVersion(domain.AskSpecVersion).
		Save(ctx)
	require.NoError(t, err)

	_, applied, err := NewGuidanceRequestService(storage, nil, nil).AnswerAs(ctx, row.ID.String(), "waive", HumanAnswerer())
	require.ErrorIs(t, err, errBatchedAsk)
	assert.False(t, applied)
}

func TestAnswerAs_should_ReturnNotFound_When_RequestDoesNotExist(t *testing.T) {
	t.Parallel()
	svc := NewGuidanceRequestService(svctest.CreateTestStorage(t), nil, nil)
	_, _, err := svc.AnswerAs(middleware.ContextWithOwnerSession(context.Background()), "5d1c8ec3-3f6b-4c0e-9a3e-0a6b4d6b1f11", "x", HumanAnswerer())
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestAnswerAs_should_WaiveCriterion_Only_When_OwnerPicksWaiveResponse(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewGuidanceRequestService(storage, nil, nil)
	ctx := context.Background()
	raw, err := domain.SerializeAcCriteria([]domain.AcCriterion{
		{Index: 0, Text: "a", Status: domain.AcStatusPending},
		{Index: 1, Text: "b", Status: domain.AcStatusPending},
	})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "w", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: raw})
	require.NoError(t, err)
	itemID := uuid.MustParse(item.ID)
	ask := func(idx int) string {
		row, err := storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
			Scope: domain.RequestScopeBacklogItem, ItemID: &itemID, QuestionType: domain.QuestionTypeMultipleChoice,
			QuestionText: domain.OwnerActionQuestionPrefix + domain.FormatOwnerActionWaiver(idx) + "AC unattainable",
			Options:      `["Waive criterion","Keep"]`,
		})
		require.NoError(t, err)
		return row.ID
	}
	statuses := func() []domain.AcStatus {
		got, err := storage.GetBacklogItem(ctx, item.ID)
		require.NoError(t, err)
		cs, err := domain.ParseAcCriteria(got.AcceptanceCriteria)
		require.NoError(t, err)
		out := make([]domain.AcStatus, len(cs))
		for i, c := range cs {
			out[i] = c.Status
		}
		return out
	}

	_, applied, err := svc.AnswerAs(middleware.ContextWithOwnerSession(ctx), ask(1), "Keep", HumanAnswerer())
	require.NoError(t, err)
	require.True(t, applied)
	assert.Equal(t, []domain.AcStatus{domain.AcStatusPending, domain.AcStatusPending}, statuses(), "other answers waive nothing")

	_, applied, err = svc.AnswerAs(middleware.ContextWithOwnerSession(ctx), ask(1), domain.OwnerActionWaiveResponse, HumanAnswerer())
	require.NoError(t, err)
	require.True(t, applied)
	assert.Equal(t, []domain.AcStatus{domain.AcStatusPending, domain.AcStatusWaived}, statuses())

	// A second waive of the same criterion is refused by storage; the answer still lands.
	_, applied, err = svc.AnswerAs(middleware.ContextWithOwnerSession(ctx), ask(1), domain.OwnerActionWaiveResponse, HumanAnswerer())
	require.NoError(t, err)
	assert.True(t, applied)
}

// ownerActionFixture is an item with four pending criteria and a way to raise owner-action requests.
func ownerActionFixture(t *testing.T) (*GuidanceRequestService, func(asker string) string, func() []domain.AcStatus, func() string) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	svc := NewGuidanceRequestService(storage, nil, nil)
	ctx := context.Background()
	criteria := make([]domain.AcCriterion, 4)
	for i := range criteria {
		criteria[i] = domain.AcCriterion{Index: i, Text: "c", Status: domain.AcStatusPending}
	}
	raw, err := domain.SerializeAcCriteria(criteria)
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "w", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: raw})
	require.NoError(t, err)
	itemID := uuid.MustParse(item.ID)
	ask := func(asker string) string {
		row, err := storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
			Scope: domain.RequestScopeBacklogItem, ItemID: &itemID, AskerSessionUUID: asker, QuestionType: domain.QuestionTypeMultipleChoice,
			QuestionText: domain.OwnerActionQuestionPrefix + domain.FormatOwnerActionWaiver(1, 2) + "unattainable",
			Options:      `["Waive criterion","Leave it"]`,
		})
		require.NoError(t, err)
		return row.ID
	}
	statuses := func() []domain.AcStatus {
		got, err := storage.GetBacklogItem(ctx, item.ID)
		require.NoError(t, err)
		cs, err := domain.ParseAcCriteria(got.AcceptanceCriteria)
		require.NoError(t, err)
		out := make([]domain.AcStatus, len(cs))
		for i, c := range cs {
			out[i] = c.Status
		}
		return out
	}
	notes := func() string {
		got, err := storage.GetBacklogItem(ctx, item.ID)
		require.NoError(t, err)
		var b strings.Builder
		for _, n := range got.ActivityNotes {
			b.WriteString(n.Message + "\n")
		}
		return b.String()
	}
	return svc, ask, statuses, notes
}

func answerRPC(t *testing.T, svc *GuidanceRequestService, id, answer, agentSession string) (*sessionv1.AnswerGuidanceRequestResponse, error) {
	t.Helper()
	req := connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: answer})
	if agentSession != "" {
		req.Header().Set("X-Stapler-Session-UUID", agentSession)
	}
	resp, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(context.Background()), req)
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

var (
	pending = domain.AcStatusPending
	waived  = domain.AcStatusWaived
)

func TestAnswerGuidanceRequest_should_WaiveEveryNamedCriterion_When_OneAnswerNamesThem(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string][]domain.AcStatus{
		"close: waive AC2-4":            {pending, waived, waived, waived},
		"waive criteria 1 and 4":        {waived, pending, pending, waived},
		domain.OwnerActionWaiveResponse: {pending, waived, waived, pending},
	} {
		svc, ask, statuses, _ := ownerActionFixture(t)
		resp, err := answerRPC(t, svc, ask(""), answer, "")
		require.NoError(t, err)
		assert.Empty(t, resp.GetNotAppliedReason(), answer)
		assert.Equal(t, want, statuses(), answer)
	}
}

func TestAnswerGuidanceRequest_should_ReportAndNoteNotApplied_When_TheAnswerChangesNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ answer, asker string }{
		{"close: waive the last ones", ""},
		{"looks fine to me", ""},
		{"waive AC 9", ""},
		{"do not waive AC1", "worker"},
	} {
		svc, ask, statuses, notes := ownerActionFixture(t)
		resp, err := answerRPC(t, svc, ask(tc.asker), tc.answer, "")
		require.NoError(t, err)
		assert.NotEmpty(t, resp.GetNotAppliedReason(), tc.answer)
		assert.Contains(t, notes(), "not applied", tc.answer)
		assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses(), tc.answer)
	}
}

func TestAnswerGuidanceRequest_should_UseTheNumbersShownOnTheItem_When_NotingTheOutcome(t *testing.T) {
	t.Parallel()
	svc, ask, _, notes := ownerActionFixture(t)
	resp, err := answerRPC(t, svc, ask(""), "waive AC 2, 9", "")
	require.NoError(t, err)
	assert.Equal(t, "criterion 9: the item has no such criterion", resp.GetNotAppliedReason())
	assert.Contains(t, notes(), "Owner waived acceptance criteria 2 via")
}

func TestAnswerGuidanceRequest_should_StaySilent_When_TheAnswerIsOfferedOrReadByTheAsker(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ answer, asker string }{{"Leave it", ""}, {"use the other fixture", "worker"}} {
		svc, ask, _, notes := ownerActionFixture(t)
		resp, err := answerRPC(t, svc, ask(tc.asker), tc.answer, "")
		require.NoError(t, err)
		assert.Empty(t, resp.GetNotAppliedReason(), tc.answer)
		assert.NotContains(t, notes(), "not applied", tc.answer)
	}
}

func TestAnswerGuidanceRequest_should_RefuseAndWaiveNothing_When_CallerIsAnAgent(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{domain.OwnerActionWaiveResponse, "waive AC 1-4"} {
		svc, ask, statuses, _ := ownerActionFixture(t)
		id := ask("")
		_, err := answerRPC(t, svc, id, answer, "5d1c8ec3-3f6b-4c0e-9a3e-0a6b4d6b1f11")
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), answer)
		assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses(), answer)
		// The request is still open for the owner.
		resp, err := answerRPC(t, svc, id, answer, "")
		require.NoError(t, err)
		assert.True(t, resp.GetApplied())
	}
}

func TestAnswerAsSession_should_AnswerAsThatSession_When_ItIsTheNamedAnswerer(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewGuidanceRequestService(storage, nil, nil)
	ctx := context.Background()
	peer := createPeerRequest(t, storage, "asker-a", "peer-b")

	_, applied, err := svc.AnswerAsSession(ctx, peer.ID, "nope", "peer-c")
	require.ErrorIs(t, err, domain.ErrAnswererForbidden)
	assert.False(t, applied)

	data, applied, err := svc.AnswerAsSession(ctx, peer.ID, "yes", "peer-b")
	require.NoError(t, err)
	assert.True(t, applied)
	assert.Equal(t, "yes", data.Answer)
	assert.Equal(t, "peer-b", data.AnswererSessionUUID)
}

func TestAnswerGuidanceRequest_should_WaiveNothing_When_QuestionOrItemDoesNotAllowIt(t *testing.T) {
	t.Parallel()
	svc, ask, statuses, notes := ownerActionFixture(t)
	owned, err := svc.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(ask("")))
	require.NoError(t, err)
	plain, err := svc.storage.CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeBacklogItem, ItemID: owned.ItemID, QuestionText: "which fixture?", QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)

	resp, err := answerRPC(t, svc, plain.ID, "waive AC 1", "")
	require.NoError(t, err)
	assert.Contains(t, resp.GetNotAppliedReason(), "not an owner-action request")
	assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses())
	assert.Contains(t, notes(), "not applied")
}

func TestAnswerGuidanceRequest_should_Refuse_When_AgentSendsOnlyTheProofHeader(t *testing.T) {
	t.Parallel()
	svc, ask, statuses, _ := ownerActionFixture(t)
	req := connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{Id: ask(""), Answer: "waive AC 1"})
	req.Header().Set(launch.MCPProofHeader, "x")
	_, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(context.Background()), req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses())
}

func TestCreateGuidanceRequest_should_Refuse_When_TextImpersonatesAnOwnerAction(t *testing.T) {
	t.Parallel()
	svc := NewGuidanceRequestService(svctest.CreateTestStorage(t), nil, nil)
	for _, text := range []string{domain.OwnerActionQuestionPrefix + "[waive criterion 1] ok?", " [owner action] ok?", "[waive AC 0] ok?"} {
		_, err := svc.CreateGuidanceRequest(context.Background(), connect.NewRequest(&sessionv1.CreateGuidanceRequestRequest{
			Scope: "standalone", QuestionText: text,
			QuestionType: "short-answer",
		}))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), text)
	}
}

func TestAnswerGuidanceRequest_should_WaiveTheSecondListedCriterion_When_OwnerTypes2(t *testing.T) {
	t.Parallel()
	svc, ask, statuses, _ := ownerActionFixture(t)
	_, err := answerRPC(t, svc, ask(""), "waive AC 2", "")
	require.NoError(t, err)
	assert.Equal(t, []domain.AcStatus{pending, waived, pending, pending}, statuses())
}

func TestAnswerGuidanceRequest_should_RefuseWaiver_When_ItemIsDoneOrArchived(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.BacklogStatus{domain.BacklogStatusDone, domain.BacklogStatusArchived} {
		storage := svctest.CreateTestStorage(t)
		svc := NewGuidanceRequestService(storage, nil, nil)
		ctx := context.Background()
		raw, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "c", Status: domain.AcStatusPending}})
		require.NoError(t, err)
		item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "w", Status: string(status), AcceptanceCriteria: raw})
		require.NoError(t, err)
		itemID := uuid.MustParse(item.ID)
		row, err := storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
			Scope: domain.RequestScopeBacklogItem, ItemID: &itemID, QuestionType: domain.QuestionTypeShortAnswer,
			QuestionText: domain.OwnerActionQuestionPrefix + "close it?",
		})
		require.NoError(t, err)

		resp, err := answerRPC(t, svc, row.ID, "waive AC 1", "")
		require.NoError(t, err)
		assert.Contains(t, resp.GetNotAppliedReason(), "can no longer be waived", status)
		got, err := storage.GetBacklogItem(ctx, item.ID)
		require.NoError(t, err)
		assert.Equal(t, raw, got.AcceptanceCriteria, status)
	}
}

func TestAnswerGuidanceRequest_should_AuditEachDeniedCriterion_When_CallerIsAnAgent(t *testing.T) {
	t.Parallel()
	svc, ask, _, _ := ownerActionFixture(t)
	id := ask("")
	_, err := answerRPC(t, svc, id, "waive AC 2, 4", "5d1c8ec3-3f6b-4c0e-9a3e-0a6b4d6b1f11")
	require.Error(t, err)

	row, err := svc.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	events, err := svc.storage.ListAcAudit(context.Background(), row.ItemID.String())
	require.NoError(t, err)
	var denied []int
	for _, e := range events {
		if e.Outcome == "denied:agent_session" {
			denied = append(denied, e.CriterionIndex)
		}
	}
	assert.ElementsMatch(t, []int{1, 3}, denied)
}

func TestAnswerGuidanceRequest_should_DeliverTextAndWaiveNothing_When_TypedOnAWaiverRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		answer, asker string
		reported      bool
	}{
		{"waive AC 2", "worker", false},
		{"use the other fixture", "worker", false},
		{"close: waive AC2-4", "", true},
	} {
		svc, ask, statuses, _ := ownerActionFixture(t)
		id := ask(tc.asker)
		resp, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(context.Background()), connect.NewRequest(
			&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: tc.answer, FreeForm: true}))
		require.NoError(t, err)
		assert.True(t, resp.Msg.GetApplied(), tc.answer)
		assert.Equal(t, tc.answer, resp.Msg.GetRequest().GetAnswer())
		assert.Equal(t, tc.reported, resp.Msg.GetNotAppliedReason() != "", tc.answer)
		assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses(), tc.answer)
	}
}

func TestAnswerGuidanceRequest_should_StayPending_When_TheWaiveButtonLabelIsTyped(t *testing.T) {
	t.Parallel()
	svc, ask, statuses, _ := ownerActionFixture(t)
	id := ask("worker")
	_, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(context.Background()), connect.NewRequest(
		&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: domain.OwnerActionWaiveResponse, FreeForm: true}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.Equal(t, []domain.AcStatus{pending, pending, pending, pending}, statuses())
	resp, err := answerRPC(t, svc, id, domain.OwnerActionWaiveResponse, "")
	require.NoError(t, err)
	assert.True(t, resp.GetApplied())
}

func answerTyped(t *testing.T, svc *GuidanceRequestService, id, answer string) *sessionv1.AnswerGuidanceRequestResponse {
	t.Helper()
	resp, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(context.Background()), connect.NewRequest(
		&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: answer, FreeForm: true}))
	require.NoError(t, err)
	require.True(t, resp.Msg.GetApplied())
	return resp.Msg
}

// unmarkedRequest is an owner-action request on the fixture's item that offers no waiver.
func unmarkedRequest(t *testing.T, svc *GuidanceRequestService, sibling string) string {
	t.Helper()
	owned, err := svc.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(sibling))
	require.NoError(t, err)
	row, err := svc.storage.CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeBacklogItem, ItemID: owned.ItemID, QuestionType: domain.QuestionTypeShortAnswer,
		QuestionText: domain.OwnerActionQuestionPrefix + "which fixture?",
	})
	require.NoError(t, err)
	return row.ID
}

func TestAnswerGuidanceRequest_should_Waive_When_DirectiveIsTypedOnAnUnmarkedOwnerAction(t *testing.T) {
	t.Parallel()
	svc, ask, statuses, _ := ownerActionFixture(t)
	resp := answerTyped(t, svc, unmarkedRequest(t, svc, ask("")), "waive AC 1")
	assert.Empty(t, resp.GetNotAppliedReason())
	assert.Equal(t, []domain.AcStatus{waived, pending, pending, pending}, statuses())
}

func TestAnswerGuidanceRequest_should_NotMentionWaiving_When_TypedTextIsNotOnAWaiverRequest(t *testing.T) {
	t.Parallel()
	svc, ask, _, _ := ownerActionFixture(t)
	resp := answerTyped(t, svc, unmarkedRequest(t, svc, ask("")), "use the other fixture")
	assert.NotContains(t, resp.GetNotAppliedReason(), "waives nothing")
}

func TestAnswerGuidanceRequest_should_StaySilent_When_AnOfferedResponseIsTypedWithNoAsker(t *testing.T) {
	t.Parallel()
	svc, ask, _, notes := ownerActionFixture(t)
	resp := answerTyped(t, svc, ask(""), "Leave it")
	assert.Empty(t, resp.GetNotAppliedReason())
	assert.NotContains(t, notes(), "not applied")
}

func TestAnswerGuidanceRequest_should_ReAskOnlyWithoutAnAsker_When_TextIsTypedOnAWaiverRequest(t *testing.T) {
	t.Parallel()
	for asker, want := range map[string]int{"": 1, "worker": 0} {
		svc, ask, _, _ := ownerActionFixture(t)
		resumed := 0
		svc.SetWaiverResumer(func(context.Context, string) { resumed++ })
		answerTyped(t, svc, ask(asker), "use the other fixture")
		assert.Equal(t, want, resumed, "asker %q", asker)
	}
}

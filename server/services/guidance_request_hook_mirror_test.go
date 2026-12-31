package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/panereply"
)

const mirrorSession = "7c1e0000-0000-4000-8000-0000000000aa"

type mirrorCounts struct {
	mu      sync.Mutex
	failed  []string
	cleared []string
}

func (c *mirrorCounts) onFailed(r string) { c.mu.Lock(); c.failed = append(c.failed, r); c.mu.Unlock() }
func (c *mirrorCounts) onCleared(r string) {
	c.mu.Lock()
	c.cleared = append(c.cleared, r)
	c.mu.Unlock()
}
func (c *mirrorCounts) failures() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.failed...)
}

// mirrorFlagOn pins askuserquestion_structured on for tests that probe the mirror itself.
func mirrorFlagOn() bool { return true }

func newTestMirror(t *testing.T) (*questionkit.GuidanceHookMirror, *session.Storage, *questionkit.PendingQuestionStore, *mirrorCounts) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	pending := questionkit.NewPendingQuestionStore(nil)
	counts := &mirrorCounts{}
	return newRealStoreMirror(storage, pending, counts), storage, pending, counts
}

// newRealStoreMirror lifts the 250 ms production bound: a race-instrumented
// SQLite write under a parallel test run can exceed it, which is not what these tests probe.
func newRealStoreMirror(storage *session.Storage, pending *questionkit.PendingQuestionStore, counts *mirrorCounts) *questionkit.GuidanceHookMirror {
	m := questionkit.NewGuidanceHookMirror(storage, pending, counts.onFailed, counts.onCleared, mirrorFlagOn)
	m.SetBound(10 * time.Second)
	return m
}

func askedFromBody(t *testing.T, question string, labels ...string) questionkit.AskedQuestion {
	t.Helper()
	opts := make([]interface{}, len(labels))
	for i, l := range labels {
		opts[i] = map[string]interface{}{"label": l, "description": "d"}
	}
	return questionkit.ParseAskUserQuestion(map[string]interface{}{"questions": []interface{}{map[string]interface{}{
		"question": question, "header": "Color", "multiSelect": false, "options": opts,
	}}})
}

func mirrorReq(t *testing.T, callID, question string, replyable bool) questionkit.HookMirrorRequest {
	t.Helper()
	return questionkit.HookMirrorRequest{SessionUUID: mirrorSession, HookCallID: callID, Asked: askedFromBody(t, question, "Red", "Green"), Replyable: replyable}
}

func guidanceRowOf(t *testing.T, s *session.Storage, id string) *domain.GuidanceRequestData {
	t.Helper()
	row, err := s.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	return row
}

func TestMirror_should_WriteHookRowWithAttributionBasedRoute(t *testing.T) {
	t.Parallel()
	m, storage, _, _ := newTestMirror(t)

	verified, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	row := guidanceRowOf(t, storage, verified)
	assert.Equal(t, domain.QuestionSourceHook, row.Source)
	assert.Equal(t, domain.RequestScopeSession, row.Scope)
	assert.Equal(t, mirrorSession, row.AskerSessionUUID)
	assert.Equal(t, domain.DeliveryRouteLiveKeystroke, row.DeliveryRoute)
	assert.Equal(t, domain.HookCallID("toolu_1"), row.HookCallID)

	viewOnly, ok := m.Mirror(mirrorReq(t, "toolu_2", "Which size?", false))
	require.True(t, ok)
	assert.Empty(t, guidanceRowOf(t, storage, viewOnly).DeliveryRoute, "view-only rows stay unrouted, never replyable")
}

func TestMirror_should_BeIdempotent_PerHookCallID(t *testing.T) {
	t.Parallel()
	m, _, _, _ := newTestMirror(t)
	first, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	again, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	assert.Equal(t, first, again)
	other, ok := m.Mirror(mirrorReq(t, "toolu_2", "Which color?", true))
	require.True(t, ok)
	assert.NotEqual(t, first, other, "identical text with a different call id is a different question")
}

// ADR-003 rule 1 accepted limitation: without a call id the payload hash is the key.
func TestMirror_should_CoalesceIdenticalPayloads_WhenNoHookCallID(t *testing.T) {
	t.Parallel()
	m, _, _, _ := newTestMirror(t)
	first, ok := m.Mirror(mirrorReq(t, "", "Which color?", true))
	require.True(t, ok)
	second, ok := m.Mirror(mirrorReq(t, "", "Which color?", true))
	require.True(t, ok)
	assert.Equal(t, first, second)
}

func TestMirror_should_RedactSecretsInQuestionsJSON(t *testing.T) {
	t.Parallel()
	m, storage, _, _ := newTestMirror(t)
	secret := "ghp_" + strings.Repeat("a", 36)
	asked := questionkit.ParseAskUserQuestion(map[string]interface{}{"questions": []interface{}{map[string]interface{}{
		"question": "Use token " + secret + "?", "header": "Tok", "multiSelect": false,
		"options": []interface{}{map[string]interface{}{"label": "Yes", "description": "token " + secret}},
	}}})
	id, ok := m.Mirror(questionkit.HookMirrorRequest{SessionUUID: mirrorSession, HookCallID: "toolu_s", Asked: asked, Replyable: true})
	require.True(t, ok)
	row := guidanceRowOf(t, storage, id)
	assert.NotContains(t, row.QuestionsJSON, secret)
	assert.NotContains(t, row.QuestionText, secret)
	assert.Contains(t, row.QuestionsJSON, "[redacted]")
}

// blockingMirrorStore blocks CreateMirroredGuidanceRequest until released.
type blockingMirrorStore struct {
	questionkit.GuidanceMirrorStore
	release chan struct{}
	err     error
}

func (b *blockingMirrorStore) CreateMirroredGuidanceRequest(ctx context.Context, req domain.GuidanceRequest, capLimit int) (*domain.GuidanceRequestData, error) {
	if b.release != nil {
		<-b.release
	}
	return nil, b.err
}

func TestMirror_should_FailOpenWithinBound_WhenRepositoryBlocksOrErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		store  *blockingMirrorStore
		reason string
	}{
		"blocks": {&blockingMirrorStore{release: make(chan struct{})}, questionkit.MirrorFailTimeout},
		"errors": {&blockingMirrorStore{err: errors.New("database is locked")}, questionkit.MirrorFailError},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			counts := &mirrorCounts{}
			m := questionkit.NewGuidanceHookMirror(tc.store, questionkit.NewPendingQuestionStore(nil), counts.onFailed, counts.onCleared, mirrorFlagOn)
			if tc.store.release != nil {
				t.Cleanup(func() { close(tc.store.release) })
			}
			// A short bound keeps the test fast; the store stays blocked until cleanup, so returning at all
			// proves Mirror gave up at its bound. The wall-clock ceiling only catches a hang, not CI jitter.
			const bound = 20 * time.Millisecond
			m.SetBound(bound)
			start := time.Now()
			id, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
			assert.Less(t, time.Since(start), 100*bound)
			assert.False(t, ok)
			assert.Empty(t, id)
			assert.Equal(t, []string{tc.reason}, counts.failures(), "counted exactly once")
		})
	}
}

func TestRehydrate_should_RestoreReplyableRows_AndFailClosedOnADifferentDialog(t *testing.T) {
	t.Parallel()
	m, storage, _, _ := newTestMirror(t)
	frame, err := os.ReadFile("../../session/testdata/reply_dialogs/question_single_select_3opts.txt")
	require.NoError(t, err)
	asked := questionkit.ParseAskUserQuestion(map[string]interface{}{"questions": []interface{}{map[string]interface{}{
		"question": "Which color should the spike use?", "header": "Color", "multiSelect": false,
		"options": []interface{}{
			map[string]interface{}{"label": "Red"}, map[string]interface{}{"label": "Green"}, map[string]interface{}{"label": "Blue"},
		},
	}}})
	id, ok := m.Mirror(questionkit.HookMirrorRequest{SessionUUID: mirrorSession, HookCallID: "toolu_1", Asked: asked, Replyable: true})
	require.True(t, ok)
	_, viewOnly := m.Mirror(mirrorReq(t, "toolu_ro", "Read only?", false))
	require.True(t, viewOnly)

	restarted := questionkit.NewPendingQuestionStore(nil) // the service restart: the in-memory cache is empty
	m2 := questionkit.NewGuidanceHookMirror(storage, restarted, nil, nil, mirrorFlagOn)
	n, err := m2.Rehydrate(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n, "the read_only row is not replyable")

	q, found := restarted.Peek(questionkit.QuestionKey{SessionUUID: mirrorSession, QuestionID: id})
	require.True(t, found, "the card's question id is the row id")
	assert.True(t, panereply.DialogMatch(string(frame), q.Dialog), "the same dialog still verifies")
	other, err := os.ReadFile("../../session/testdata/reply_dialogs/question_wrapped_2opts.txt")
	require.NoError(t, err)
	assert.False(t, panereply.DialogMatch(string(other), q.Dialog), "a different dialog on screen: DialogMatch fails, so nothing is written")
}

func TestEnsureRegistered_should_ReRegisterAnOpenRow_AfterTheCacheTTL(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	now := time.Now()
	clock := func() time.Time { return now }
	cache := questionkit.NewPendingQuestionStore(clock)
	m := newRealStoreMirror(storage, cache, &mirrorCounts{})
	id, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	key := questionkit.QuestionKey{SessionUUID: mirrorSession, QuestionID: id}
	require.False(t, peeked(cache, key), "never registered by Mirror itself")

	require.True(t, m.EnsureRegistered(context.Background(), key))
	now = now.Add(45 * time.Minute)
	assert.False(t, peeked(cache, key), "past the 30-minute TTL")
	assert.True(t, m.EnsureRegistered(context.Background(), key), "the durable row re-registers it")

	require.NoError(t, m.Clear(context.Background(), id, domain.CancelReasonDialogGone))
	now = now.Add(45 * time.Minute)
	assert.False(t, m.EnsureRegistered(context.Background(), key), "a cleared row is never re-registered")
}

func TestClear_should_FreeCapSlots_SoASixthQuestionMirrors(t *testing.T) {
	t.Parallel()
	m, storage, _, counts := newTestMirror(t)
	ctx := context.Background()
	var ids []string
	for i := 1; i <= 5; i++ {
		id, ok := m.Mirror(mirrorReq(t, fmt.Sprintf("toolu_%d", i), fmt.Sprintf("Question %d?", i), true))
		require.Truef(t, ok, "question %d mirrors because the earlier ones were cleared", i)
		require.NoError(t, m.Clear(ctx, id, domain.CancelReasonAnsweredInTerminal))
		ids = append(ids, id)
	}
	sixth, ok := m.Mirror(mirrorReq(t, "toolu_6", "Question 6?", true))
	require.True(t, ok)
	assert.Empty(t, counts.failures())
	assert.Len(t, counts.cleared, 5)
	for _, id := range ids {
		row := guidanceRowOf(t, storage, id)
		assert.Equal(t, domain.CancelReasonAnsweredInTerminal, row.CancelReason)
		assert.NotNil(t, row.CancelledAt)
	}
	assert.Nil(t, guidanceRowOf(t, storage, sixth).CancelledAt)
}

func TestMirror_should_HitTheCap_WhenNothingIsCleared(t *testing.T) {
	t.Parallel()
	m, _, _, counts := newTestMirror(t)
	for i := 1; i <= 4; i++ {
		_, ok := m.Mirror(mirrorReq(t, fmt.Sprintf("toolu_%d", i), fmt.Sprintf("Question %d?", i), true))
		require.True(t, ok)
	}
	_, ok := m.Mirror(mirrorReq(t, "toolu_5", "Question 5?", true))
	assert.False(t, ok)
	assert.Equal(t, []string{questionkit.MirrorFailCapped}, counts.failures())
}

func TestClearByHookCall_should_CancelOnlyThatCallsRow(t *testing.T) {
	t.Parallel()
	m, storage, _, _ := newTestMirror(t)
	a, _ := m.Mirror(mirrorReq(t, "toolu_a", "A?", true))
	b, _ := m.Mirror(mirrorReq(t, "toolu_b", "B?", true))
	require.NoError(t, m.ClearByHookCall(context.Background(), mirrorSession, "toolu_a", domain.CancelReasonAnsweredInTerminal))
	assert.NotNil(t, guidanceRowOf(t, storage, a).CancelledAt)
	assert.Nil(t, guidanceRowOf(t, storage, b).CancelledAt)
}

func TestNotifyAnswered_should_BeSuppressed_ForHookSourceRows(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(10)
	svc := guidance.NewGuidanceRequestService(storage, &notify.EventBusNotifier{Bus: bus}, nil)
	m := newRealStoreMirror(storage, questionkit.NewPendingQuestionStore(nil), &mirrorCounts{})
	id, ok := m.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	ctx := context.Background()
	ch, subID := bus.Subscribe(ctx)
	defer bus.Unsubscribe(subID)

	resp, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(ctx), connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: "Red"}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.GetApplied())
	select {
	case ev := <-ch:
		t.Fatalf("unexpected notification for a hook-source answer: %+v", ev)
	default:
	}
}

func peeked(s *questionkit.PendingQuestionStore, k questionkit.QuestionKey) bool {
	_, ok := s.Peek(k)
	return ok
}

// Story 4.5: a peer answer reaches the asker through its guidance_answered wake, so no
// human-guidance notifyAnswered notification is created for the asker.
func TestNotifyAnswered_should_BeSuppressed_ForPeerRows_ButNotForAgentRows(t *testing.T) {
	t.Parallel()
	const asker, peer = "asker-uuid", "peer-uuid"
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(10)
	svc := guidance.NewGuidanceRequestService(storage, &notify.EventBusNotifier{Bus: bus}, nil)
	ctx := context.Background()
	ch, subID := bus.Subscribe(ctx)
	defer bus.Unsubscribe(subID)

	peerReq, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: asker, Source: domain.QuestionSourcePeer,
		AskerSessionUUID: asker, AnswererKind: domain.AnswererKindSession, AnswererSessionUUID: peer,
		QuestionText: "How do I run the linter?", QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)
	row, err := storage.CreateMirroredGuidanceRequest(ctx, peerReq, 0)
	require.NoError(t, err)

	_, applied, err := svc.AnswerAs(ctx, row.ID, "make lint", guidance.SessionAnswerer(peer))
	require.NoError(t, err)
	require.True(t, applied)
	select {
	case ev := <-ch:
		t.Fatalf("unexpected notification for a peer answer: %+v", ev)
	default:
	}

	agent, err := storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeSession, SessionUUID: asker, QuestionText: "Ship it?", QuestionType: domain.QuestionTypeYesNo,
	})
	require.NoError(t, err)
	_, applied, err = svc.AnswerAs(middleware.ContextWithOwnerSession(ctx), agent.ID, "yes", guidance.HumanAnswerer())
	require.NoError(t, err)
	require.True(t, applied)
	select {
	case <-ch:
	default:
		t.Fatal("an agent-created answer still notifies (the suppression is per source, not global)")
	}
}

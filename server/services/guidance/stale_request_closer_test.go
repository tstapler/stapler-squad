package guidance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

type closerFixture struct {
	storage *session.Storage
	mirror  *questionkit.GuidanceHookMirror
	closer  *StaleRequestCloser
	retired []string
	pane    string
}

func newCloserFixture(t *testing.T) *closerFixture {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	counts := &mirrorCounts{}
	f := &closerFixture{storage: storage}
	f.mirror = newRealStoreMirror(storage, questionkit.NewPendingQuestionStore(nil), counts)
	f.closer = NewStaleRequestCloser(storage, func(context.Context, string) (string, error) { return f.pane, nil }, f.mirror, counts.onCleared)
	f.closer.grace = 0
	f.mirror.SetPaneCapture(func(context.Context, string) (string, error) { return f.pane, nil })
	f.closer.SetCardRetirer(func(id string) { f.retired = append(f.retired, id) })
	return f
}

func (f *closerFixture) item(t *testing.T, status domain.BacklogStatus) *backlogdto.BacklogItemData {
	t.Helper()
	item, err := f.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "t", Status: string(status)})
	require.NoError(t, err)
	return item
}

func (f *closerFixture) ask(t *testing.T, itemID, question string) (*domain.GuidanceRequestData, error) {
	t.Helper()
	id := uuid.MustParse(itemID)
	return f.storage.CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeBacklogItem, ItemID: &id, QuestionText: question, QuestionType: domain.QuestionTypeYesNo,
	})
}

func paneFixture(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", "..", "..", "session", "testdata"}, path...)...))
	require.NoError(t, err)
	return string(b)
}

// onScreenReq asks exactly the question the captured single-select dialog shows.
func onScreenReq(callID string) questionkit.HookMirrorRequest {
	labels := []string{"Red", "Green", "Blue"}
	options := make([]interface{}, 0, len(labels))
	for _, label := range labels {
		options = append(options, map[string]interface{}{"label": label, "description": "d"})
	}
	asked := questionkit.ParseAskUserQuestion(map[string]interface{}{"questions": []interface{}{map[string]interface{}{
		"question": "Which color should the spike use?", "header": "Color", "multiSelect": false, "options": options,
	}}})
	return questionkit.HookMirrorRequest{SessionUUID: mirrorSession, HookCallID: callID, Asked: asked, Replyable: true}
}

func (f *closerFixture) row(t *testing.T, id string) *domain.GuidanceRequestData {
	t.Helper()
	row, err := f.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	return row
}

func TestStaleRequestCloser_should_CancelWithoutAnswerAndWithoutWake_WhenItemIsClosed(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.BacklogStatus{domain.BacklogStatusDone, domain.BacklogStatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newCloserFixture(t)
			item := f.item(t, status)
			req, err := f.ask(t, item.ID, "Waive?")
			require.NoError(t, err)
			action, err := domain.NewWakeAction(domain.WakeActionSteerText, "answered")
			require.NoError(t, err)
			wake, _, err := f.storage.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
				OwnerSessionUUID: mirrorSession, Spec: domain.GuidanceAnsweredSpec{GuidanceRequestID: req.ID}, Action: action,
			})
			require.NoError(t, err)

			f.closer.HandleEvent(ctx, events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Item: item}))

			row := f.row(t, req.ID)
			assert.Equal(t, domain.GuidanceRequestStatusCancelled, row.Status())
			assert.Equal(t, domain.CancelReasonItemClosed, row.CancelReason)
			assert.Empty(t, row.Answer)
			got, err := f.storage.GetWakeTrigger(ctx, uuid.MustParse(wake.ID))
			require.NoError(t, err)
			assert.Equal(t, domain.WakeStatusCancelled, got.Status)
			assert.Equal(t, []string{req.ID}, f.retired)
		})
	}
}

func TestStaleRequestCloser_Sweep_should_CancelSeededStaleRows_AndKeepLiveOnes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCloserFixture(t)
	doneItem, liveItem := f.item(t, domain.BacklogStatusDone), f.item(t, domain.BacklogStatusInProgress)
	stale, err := f.ask(t, doneItem.ID, "old?")
	require.NoError(t, err)
	live, err := f.ask(t, liveItem.ID, "still needed?")
	require.NoError(t, err)

	// A later question in a session replaces the earlier dialog; the newest stays while on screen.
	f.mirror.SetSupersedeGrace(time.Hour) // seed the backlog as the old code left it: two open rows
	older, ok := f.mirror.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	newer, ok := f.mirror.Mirror(onScreenReq("toolu_2"))
	require.True(t, ok)
	f.pane = paneFixture(t, "reply_dialogs", "question_single_select_3opts.txt")

	f.closer.Sweep(ctx)
	f.closer.Sweep(ctx)

	assert.Equal(t, domain.CancelReasonItemClosed, f.row(t, stale.ID).CancelReason)
	assert.Equal(t, domain.CancelReasonDialogReplaced, f.row(t, older).CancelReason)
	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, live.ID).Status())
	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, newer).Status())
}

func TestStaleRequestCloser_Sweep_should_CancelAGoneDialog_OnlyOnTheSecondAgreeingSample(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCloserFixture(t)
	id, ok := f.mirror.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	f.pane = paneFixture(t, "dialog_presence", "idle_composer.txt")

	f.closer.Sweep(ctx)
	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, id).Status(), "one sample is not proof")
	f.closer.Sweep(ctx)
	assert.Equal(t, domain.CancelReasonDialogGone, f.row(t, id).CancelReason)
}

func TestMirror_should_CancelTheEarlierQuestion_WhenALaterOneArrives(t *testing.T) {
	t.Parallel()
	f := newCloserFixture(t)
	f.mirror.SetSupersedeGrace(0)
	older, ok := f.mirror.Mirror(mirrorReq(t, "toolu_1", "Which color?", true))
	require.True(t, ok)
	f.pane = paneFixture(t, "dialog_presence", "idle_composer.txt")
	newer, ok := f.mirror.Mirror(mirrorReq(t, "toolu_2", "Which shade?", true))
	require.True(t, ok)

	// Tidying runs after Mirror has replied.
	require.Eventually(t, func() bool { return f.row(t, older).CancelReason == domain.CancelReasonDialogReplaced }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, newer).Status())

	again, ok := f.mirror.Mirror(mirrorReq(t, "toolu_2", "Which shade?", true))
	require.True(t, ok)
	assert.Equal(t, newer, again, "a re-fired hook keeps its row")
}

func TestPendingCap_should_NotCountCancelledRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCloserFixture(t)
	item := f.item(t, domain.BacklogStatusInProgress)
	var first string
	for i, q := range []string{"a?", "b?", "c?", "d?"} {
		req, err := f.ask(t, item.ID, q)
		require.NoError(t, err)
		if i == 0 {
			first = req.ID
		}
	}
	_, err := f.ask(t, item.ID, "e?")
	require.ErrorIs(t, err, domain.ErrPendingCapExceeded)

	applied, err := f.storage.CancelGuidanceRequest(ctx, uuid.MustParse(first), domain.CancelReasonItemClosed.String())
	require.NoError(t, err)
	require.True(t, applied)
	_, err = f.ask(t, item.ID, "e?")
	assert.NoError(t, err)
}

func TestStaleRequestCloser_should_KeepARequest_WhenItWasAskedAfterTheItemClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCloserFixture(t)
	item := f.item(t, domain.BacklogStatusReview)
	before, err := f.ask(t, item.ID, "before?")
	require.NoError(t, err)
	_, err = f.storage.RawTransitionBacklogItemStatus(ctx, item.ID, domain.BacklogStatusDone, nil, "test")
	require.NoError(t, err)
	after, err := f.ask(t, item.ID, "run the device check?")
	require.NoError(t, err)

	f.closer.Sweep(ctx)

	assert.Equal(t, domain.CancelReasonItemClosed, f.row(t, before.ID).CancelReason)
	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, after.ID).Status())
}

type faultyItemStore struct {
	staleStore
	err error
}

func (s faultyItemStore) GetBacklogItem(context.Context, string) (*backlogdto.BacklogItemData, error) {
	return nil, s.err
}

func TestStaleRequestCloser_Sweep_should_CancelForADeletedItem_AndKeepOnAReadError(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want domain.GuidanceRequestStatus
	}{
		"deleted":    {domain.ErrNotFound, domain.GuidanceRequestStatusCancelled},
		"read error": {errors.New("database is locked"), domain.GuidanceRequestStatusPending},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCloserFixture(t)
			req, err := f.ask(t, f.item(t, domain.BacklogStatusInProgress).ID, "q?")
			require.NoError(t, err)
			f.closer.store = faultyItemStore{staleStore: f.storage, err: tc.err}

			f.closer.Sweep(context.Background())

			assert.Equal(t, tc.want, f.row(t, req.ID).Status())
		})
	}
}

func TestStaleRequestCloser_Run_should_SweepAtStartup_AndReactToItemEvents(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(context.Background())
	f := newCloserFixture(t)
	f.closer.confirm = time.Hour
	seeded, err := f.ask(t, f.item(t, domain.BacklogStatusDone).ID, "seeded?")
	require.NoError(t, err)
	live := f.item(t, domain.BacklogStatusInProgress)
	req, err := f.ask(t, live.ID, "live?")
	require.NoError(t, err)
	status := func(id string) domain.GuidanceRequestStatus {
		row, err := f.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
		if err != nil {
			return ""
		}
		return row.Status()
	}
	bus := events.NewEventBus(8)
	done := make(chan struct{})
	go func() { defer close(done); f.closer.Run(ctx, bus) }()
	t.Cleanup(func() { stop(); <-done })

	require.Eventually(t, func() bool { return status(seeded.ID) == domain.GuidanceRequestStatusCancelled }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, domain.GuidanceRequestStatusPending, status(req.ID))
	closed, err := f.storage.RawTransitionBacklogItemStatus(context.Background(), live.ID, domain.BacklogStatusArchived, nil, "test")
	require.NoError(t, err)
	bus.Publish(events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Item: closed}))
	require.Eventually(t, func() bool { return status(req.ID) == domain.GuidanceRequestStatusCancelled }, 5*time.Second, 5*time.Millisecond)
}

type answeredMeanwhileStore struct{ staleStore }

func (answeredMeanwhileStore) CancelGuidanceRequest(context.Context, uuid.UUID, string) (bool, error) {
	return false, nil
}

func TestStaleRequestCloser_should_KeepTheAnswerWake_WhenTheAnswerWinsTheRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCloserFixture(t)
	req, err := f.ask(t, f.item(t, domain.BacklogStatusDone).ID, "q?")
	require.NoError(t, err)
	action, err := domain.NewWakeAction(domain.WakeActionSteerText, "answered")
	require.NoError(t, err)
	wake, _, err := f.storage.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
		OwnerSessionUUID: mirrorSession, Spec: domain.GuidanceAnsweredSpec{GuidanceRequestID: req.ID}, Action: action,
	})
	require.NoError(t, err)
	f.closer.store = answeredMeanwhileStore{staleStore: f.storage}

	f.closer.Sweep(ctx)

	got, err := f.storage.GetWakeTrigger(ctx, uuid.MustParse(wake.ID))
	require.NoError(t, err)
	assert.NotEqual(t, domain.WakeStatusCancelled, got.Status)
	assert.Empty(t, f.retired)
}

func TestStaleRequestCloser_Sweep_should_KeepAnOlderQuestion_WhenThePaneProvesNothing(t *testing.T) {
	t.Parallel()
	f := newCloserFixture(t)
	f.mirror.SetSupersedeGrace(time.Hour)
	older, ok := f.mirror.Mirror(mirrorReq(t, "toolu_1", "Which color?", false))
	require.True(t, ok)
	_, ok = f.mirror.Mirror(mirrorReq(t, "toolu_2", "Which shade?", true))
	require.True(t, ok)
	f.pane = "" // unreadable layout

	f.closer.Sweep(context.Background())
	f.closer.Sweep(context.Background())

	assert.Equal(t, domain.GuidanceRequestStatusPending, f.row(t, older).Status())
}

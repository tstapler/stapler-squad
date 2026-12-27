package reads

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

type failingSender struct{ err error }

func (f failingSender) Send(*sessionv1.BacklogItemEvent) error { return f.err }

// A send failure ends the stream from the phase that hit it. It returns while ctx
// is still live, so only the handler's own deferred Unsubscribe can release the
// subscription.
func TestWatchBacklogItems_should_ReturnAndUnsubscribe_When_SendFails(t *testing.T) {
	t.Parallel()
	svc, storage, bus := newTestReadHandlersWithBus(t)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "i", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)
	bus.Publish(events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Kind: events.BacklogChangeItemUpdated, Item: item}))
	bus.Publish(events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Kind: events.BacklogChangeItemUpdated, Item: item}))
	sendErr := errors.New("client gone")

	for name, tc := range map[string]struct {
		afterSeq uint64
		want     string
	}{
		"snapshot": {0, "failed to send initial backlog snapshot"},
		"replay":   {1, "failed to send replayed backlog event"},
	} {
		err := svc.watchBacklogItems(context.Background(), &sessionv1.WatchBacklogItemsRequest{AfterSeq: tc.afterSeq}, failingSender{sendErr})

		require.ErrorIs(t, err, sendErr, name)
		assert.ErrorContains(t, err, tc.want, name)
		assert.Zero(t, bus.SubscriberCount(), name)
	}
}

// Without storage a fresh connection skips the snapshot and sends only the marker.
func TestWatchBacklogItems_should_SendOnlyTheMarker_When_StorageIsNil(t *testing.T) {
	t.Parallel()
	svc := newTestReadHandlers(nil, events.NewEventBus(4))
	sendErr := errors.New("client gone")

	err := svc.watchBacklogItems(t.Context(), &sessionv1.WatchBacklogItemsRequest{}, failingSender{sendErr})

	require.ErrorIs(t, err, sendErr)
	assert.ErrorContains(t, err, "failed to send snapshot-complete marker")
}

type testWorktree struct{ uuid, base, branch string }

// The base is where the first work session branched and the head is the latest one's
// branch; without a worktree row they fall back to HEAD~1 and the last commit.
func TestItemDiffRange_should_SpanTheEarliestBaseToTheLatestHead(t *testing.T) {
	t.Parallel()
	start := time.Now()
	twoSessions := []backlogdto.ItemSessionSummary{
		{SessionUUID: "second", Role: instance.SessionRoleWork, CreatedAt: start.Add(time.Minute), LastCommitSha: "last-sha"},
		{SessionUUID: "first", Role: instance.SessionRoleWork, CreatedAt: start},
	}
	for name, tc := range map[string]struct {
		sessions           []backlogdto.ItemSessionSummary
		worktrees          []testWorktree
		wantBase, wantHead string
	}{
		"recorded":         {twoSessions, []testWorktree{{"first", "base-one", "feature-one"}, {"second", "base-two", "feature-two"}}, "base-one", "feature-two"},
		"no worktree row":  {twoSessions, []testWorktree{{"first", "base-one", "feature-one"}}, "base-one", "last-sha"},
		"no earliest row":  {twoSessions, []testWorktree{{"second", "base-two", "feature-two"}}, "HEAD~1", "feature-two"},
		"no work sessions": {nil, nil, "HEAD~1", ""},
	} {
		repo := session.NewTestEntRepository(t)
		storage, err := session.NewStorageWithRepository(repo)
		require.NoError(t, err)
		for _, w := range tc.worktrees {
			require.NoError(t, repo.Create(t.Context(), domain.InstanceData{
				Title: w.uuid, UUID: w.uuid, Path: "/repo", Status: domain.Paused, Program: "claude", CreatedAt: start, UpdatedAt: start,
				Worktree: domain.GitWorktreeData{RepoPath: "/repo", WorktreePath: "/wt/" + w.uuid, SessionName: w.uuid, BranchName: w.branch, BaseCommitSHA: w.base},
			}), name)
		}

		base, head := newTestReadHandlers(storage, nil).itemDiffRange(t.Context(), tc.sessions)

		assert.Equal(t, tc.wantBase, base, name)
		assert.Equal(t, tc.wantHead, head, name)
	}
}

// Published payloads can lack the source plugin, so replay fills it in before filtering.
func TestReplayMissedEvents_should_FilterOnTheStoredSourcePlugin(t *testing.T) {
	t.Parallel()
	storage := svctest.NewForwardSyncTestStorage(t)
	sourceID := svctest.CreateForwardSyncTestSource(t, storage, "linear", false, "")
	wanted := *svctest.CreateForwardSyncTestItem(t, storage, sourceID, "ENG-1", nil)
	wanted.SourcePluginID, wanted.SourceID = "", ""
	other, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "local", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)
	bus := events.NewEventBus(16)
	svc := newTestReadHandlers(storage, bus)
	baseline := events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Kind: events.BacklogChangeItemUpdated, Item: other})
	bus.Publish(baseline)
	for _, item := range []*backlogdto.BacklogItemData{other, &wanted} {
		bus.Publish(events.NewBacklogItemChangedEvent(&events.BacklogItemEventPayload{Kind: events.BacklogChangeItemUpdated, Item: item}))
	}
	sender := &fakeBacklogItemEventSender{}

	sent, err := svc.replayMissedEvents(t.Context(), bus,
		&sessionv1.WatchBacklogItemsRequest{AfterSeq: baseline.Seq, SourcePluginFilter: []string{"linear"}}, sender, nil)

	require.NoError(t, err)
	require.Equal(t, 1, sent)
	assert.Equal(t, wanted.ID, sender.Sent()[0].GetItemUpdated().GetItemId())
}

func TestListBacklogItems_should_MarkDuplicatePending_When_AReviewItemHasADuplicateRef(t *testing.T) {
	t.Parallel()
	svc, storage, _ := newTestReadHandlersWithBus(t)
	ctx := t.Context()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "dup", Status: string(domain.BacklogStatusReview)})
	require.NoError(t, err)
	is, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: "dup-work", SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	require.NoError(t, storage.UpdateItemSessionVerificationNotes(ctx, is.ID, "duplicate_ref=abc123 reason"))

	resp, err := svc.ListBacklogItems(ctx, connect.NewRequest(&sessionv1.ListBacklogItemsRequest{}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.Items, 1)
	assert.True(t, resp.Msg.Items[0].DuplicatePending)
	assert.Equal(t, "abc123", resp.Msg.Items[0].DuplicateRef)
}

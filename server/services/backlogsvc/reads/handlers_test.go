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

// The base is where the first work session branched; the head is the latest one's branch.
func TestItemDiffRange_should_SpanTheEarliestBaseToTheLatestBranch(t *testing.T) {
	t.Parallel()
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	svc := newTestReadHandlers(storage, nil)
	start := time.Now()
	sessions := []backlogdto.ItemSessionSummary{
		{SessionUUID: "second", Role: instance.SessionRoleWork, CreatedAt: start.Add(time.Minute), LastCommitSha: "stale"},
		{SessionUUID: "first", Role: instance.SessionRoleWork, CreatedAt: start},
	}
	for _, w := range []struct{ uuid, base, branch string }{{"first", "base-one", "feature-one"}, {"second", "base-two", "feature-two"}} {
		require.NoError(t, repo.Create(t.Context(), domain.InstanceData{
			Title: w.uuid, UUID: w.uuid, Path: "/repo", Status: domain.Paused, Program: "claude", CreatedAt: start, UpdatedAt: start,
			Worktree: domain.GitWorktreeData{RepoPath: "/repo", WorktreePath: "/wt/" + w.uuid, SessionName: w.uuid, BranchName: w.branch, BaseCommitSHA: w.base},
		}))
	}

	base, head := svc.itemDiffRange(t.Context(), sessions)

	assert.Equal(t, "base-one", base)
	assert.Equal(t, "feature-two", head)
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

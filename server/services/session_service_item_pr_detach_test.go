package services

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/prset"
)

func seedItemDirectPR(t *testing.T, fix *forkTestFixture, status domain.BacklogStatus, number int) (string, domain.PRRef) {
	t.Helper()
	item, err := fix.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "detach item", Status: string(status)})
	require.NoError(t, err)
	ref, err := domain.NewPRRef("", "acme", "app", number)
	require.NoError(t, err)
	_, err = fix.storage.AttachItemPR(context.Background(), item.ID, ref,
		domain.PRLink{Role: domain.PRRolePrimary, Source: domain.AttachSourceManual, Initial: domain.PRInitial{State: domain.PRStateUnknown}})
	require.NoError(t, err)
	return item.ID, ref
}

func TestDetachItemPullRequest_ShouldDeleteLinkAndTombstone_ForItemInAnyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.BacklogStatus{domain.BacklogStatus("in_progress"), domain.BacklogStatus("done")} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			fix := setupForkTestFixture(t)
			defer fix.cleanup()
			itemID, ref := seedItemDirectPR(t, fix, status, 41)

			_, err := fix.svc.DetachItemPullRequest(context.Background(), connect.NewRequest(
				&sessionv1.DetachItemPullRequestRequest{ItemId: itemID, Pr: protoRef(41)}))
			require.NoError(t, err)

			guards, err := fix.storage.ListItemGuardViewsByItemIDs(context.Background(), []string{itemID})
			require.NoError(t, err)
			assert.Empty(t, guards[itemID].Direct, "link gone, so the verdict and the sweeper stop counting it")

			res, err := fix.storage.AttachItemPR(context.Background(), itemID, ref,
				domain.PRLink{Role: domain.PRRolePrimary, Source: domain.AttachSourceBranchDiscovery})
			require.NoError(t, err)
			assert.True(t, res.Tombstoned, "an automatic re-attach is blocked by the item tombstone")
		})
	}
}

func TestDetachItemPullRequest_ShouldNotTouchSessionLinks(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	defer fix.cleanup()
	itemID, _ := seedItemDirectPR(t, fix, domain.BacklogStatus("in_progress"), 42)
	addLivePRSession(t, fix, "u1", "uuid-u1", prSpec{42, domain.PRStateOpen, false})

	_, err := fix.svc.DetachItemPullRequest(context.Background(), connect.NewRequest(
		&sessionv1.DetachItemPullRequestRequest{ItemId: itemID, Pr: protoRef(42)}))
	require.NoError(t, err)

	views, err := fix.storage.ListSessionPRViewsByUUIDs(context.Background(), []string{"uuid-u1"})
	require.NoError(t, err)
	assert.Len(t, views["uuid-u1"], 1, "the session keeps its own link to the same PR")
}

func TestDetachItemPullRequest_ShouldRejectBadRequests(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	defer fix.cleanup()
	itemID, _ := seedItemDirectPR(t, fix, domain.BacklogStatus("in_progress"), 43)
	call := func(r *sessionv1.DetachItemPullRequestRequest) connect.Code {
		_, err := fix.svc.DetachItemPullRequest(context.Background(), connect.NewRequest(r))
		require.Error(t, err)
		return connect.CodeOf(err)
	}
	assert.Equal(t, connect.CodeInvalidArgument, call(&sessionv1.DetachItemPullRequestRequest{Pr: protoRef(43)}))
	assert.Equal(t, connect.CodeInvalidArgument, call(&sessionv1.DetachItemPullRequestRequest{ItemId: itemID}))
	assert.Equal(t, connect.CodeFailedPrecondition, call(&sessionv1.DetachItemPullRequestRequest{ItemId: itemID, Pr: protoRef(99)}))
}

type recordingCleaner struct{ items []string }

func (r *recordingCleaner) CleanupTerminalItem(_ context.Context, itemID string) session.CleanupOutcome {
	r.items = append(r.items, itemID)
	return session.CleanupDoneOutcome()
}

// An item detach of a PR the current round's session also links removes it from the
// item's verdict (the item tombstone filters the derived set) but keeps the session link.
func TestDetachItemPullRequest_ShouldRemovePRFromVerdict_WhenAlsoReachableViaCurrentRoundSession(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	defer fix.cleanup()
	ctx := context.Background()
	itemID, _ := seedItemDirectPR(t, fix, domain.BacklogStatus("in_progress"), 42)
	addLivePRSession(t, fix, "u1", "uuid-u1", prSpec{42, domain.PRStateOpen, false})
	_, err := fix.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: "uuid-u1", SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	before, err := fix.storage.ItemPRs(ctx, itemID)
	require.NoError(t, err)
	require.Equal(t, prset.ItemVerdictOpen, prset.ItemPRVerdict(before))

	_, err = fix.svc.DetachItemPullRequest(ctx, connect.NewRequest(&sessionv1.DetachItemPullRequestRequest{ItemId: itemID, Pr: protoRef(42)}))
	require.NoError(t, err)

	after, err := fix.storage.ItemPRs(ctx, itemID)
	require.NoError(t, err)
	assert.Equal(t, prset.ItemVerdictNoPRs, prset.ItemPRVerdict(after), "the round's own link no longer counts for the item")
	views, err := fix.storage.ListSessionPRViewsByUUIDs(ctx, []string{"uuid-u1"})
	require.NoError(t, err)
	assert.Len(t, views["uuid-u1"], 1, "but the session keeps its link (and its worktree hold)")
}

func TestDetachItemPullRequest_ShouldRerunCleanupGate_ForFinishedItemsOnly(t *testing.T) {
	t.Parallel()
	for status, want := range map[domain.BacklogStatus]bool{domain.BacklogStatus("done"): true, domain.BacklogStatus("archived"): true, domain.BacklogStatus("in_progress"): false} {
		status, want := status, want
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			fix := setupForkTestFixture(t)
			defer fix.cleanup()
			cleaner := &recordingCleaner{}
			fix.svc.SetItemCleaner(cleaner)
			itemID, _ := seedItemDirectPR(t, fix, status, 44)

			_, err := fix.svc.DetachItemPullRequest(context.Background(), connect.NewRequest(&sessionv1.DetachItemPullRequestRequest{ItemId: itemID, Pr: protoRef(44)}))
			require.NoError(t, err)

			if want {
				assert.Equal(t, []string{itemID}, cleaner.items)
			} else {
				assert.Empty(t, cleaner.items)
			}
		})
	}
}

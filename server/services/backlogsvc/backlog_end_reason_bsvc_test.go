package backlogsvc

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// endReasons returns the end_reason of every ended item session of role.
func endReasons(t *testing.T, storage *session.Storage, itemID, role string) []string {
	t.Helper()
	sessions, err := storage.ListItemSessions(context.Background(), itemID)
	require.NoError(t, err)
	var out []string
	for _, is := range sessions {
		if is.Role == role && is.EndedAt != nil {
			out = append(out, is.EndReason)
		}
	}
	return out
}

func TestTriggerTriage_should_RecordOtherWithDetail_When_NoCriterionCanBeDerived(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	svc.SetHeadlessPool(&fakeHeadlessPool{response: `{"summary":"s","acceptance_criteria":[],"suggestions":[],"tasks":[]}`})
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "no criteria", Status: string(domain.BacklogStatusIdea), Priority: 3, RepoPath: t.TempDir(),
	})
	require.NoError(t, err)

	_, err = svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	wait.RequireEventually(t, func() bool {
		return len(endReasons(t, storage, item.ID, string(instance.SessionRoleTriage))) == 1
	}, 10*time.Second, 20*time.Millisecond, "triage session ended")
	sessions, err := storage.ListItemSessions(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, "other", sessions[0].EndReason)
	assert.Contains(t, sessions[0].ErrorDetail, "acceptance criterion")
}

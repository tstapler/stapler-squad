package julesrpc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/jules"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

type branchDispatch struct {
	guard   *fakeJulesTransitionGuard
	client  *svctest.FakeJulesSessionCreator
	cfg     *config.Config
	created []string
	// existed and createErr script the fake branch creator.
	existed   bool
	createErr error
}

// run dispatches a fresh ready item with CreateBranchIfMissing set.
func (b *branchDispatch) run(t *testing.T, mutate func(*session.Storage)) (JulesDispatchResult, int, error) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	item := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "branch dispatch item")
	b.cfg = svctest.NewTestJulesConfig(item.RepoPath)
	if b.guard == nil {
		b.guard = &fakeJulesTransitionGuard{}
	}
	b.client = &svctest.FakeJulesSessionCreator{}
	if mutate != nil {
		mutate(storage)
	}
	svc := NewJulesDispatchService(storage, b.guard, b.client, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return b.cfg })
	svc.SetBranchCreator(func(_ context.Context, ref githubpkg.RepoRef, branch string) (bool, error) {
		assert.Zero(t, b.client.CallCount(), "branch must exist before CreateSession")
		b.created = append(b.created, ref.String()+"@"+branch)
		return !b.existed, b.createErr
	})
	req, err := NewJulesDispatchRequest(item.ID, "jules/item", "do it")
	require.NoError(t, err)
	req.CreateBranchIfMissing = true

	result, dispatchErr := svc.DispatchToJules(t.Context(), item, req)
	sessions, err := storage.ListItemSessions(t.Context(), item.ID)
	require.NoError(t, err)
	return result, len(sessions), dispatchErr
}

func TestDispatchToJules_should_CreateBranchThenSession_When_BranchMissing(t *testing.T) {
	t.Parallel()
	b := &branchDispatch{}
	result, _, err := b.run(t, nil)

	require.NoError(t, err)
	assert.Equal(t, []string{"tstapler/stapler-squad@jules/item"}, b.created)
	assert.Equal(t, jules.GitHubBranchRef("jules/item"), result.CreatedBranch)
	assert.Equal(t, 1, b.client.CallCount())
}

func TestDispatchToJules_should_ReportNoCreatedBranch_When_BranchAlreadyExists(t *testing.T) {
	t.Parallel()
	b := &branchDispatch{existed: true}
	result, _, err := b.run(t, nil)

	require.NoError(t, err)
	assert.Empty(t, result.CreatedBranch)
	assert.Equal(t, 1, b.client.CallCount())
}

func TestDispatchToJules_should_ShowWriteAccessMessageAndReserveNothing_When_RefDenied(t *testing.T) {
	t.Parallel()
	b := &branchDispatch{createErr: githubpkg.ErrRefWriteDenied}
	_, sessions, err := b.run(t, nil)

	require.ErrorIs(t, err, ErrJulesBranchWriteDenied)
	assert.Equal(t, "Jules branch creation requires write access to the repository. Check your GitHub token's permissions.", err.Error())
	assert.Zero(t, b.client.CallCount())
	assert.Zero(t, sessions, "a failed branch creation must not consume the daily cap")
}

func TestDispatchToJules_should_NotTouchGitHub_When_AGuardRejects(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*testing.T, *branchDispatch, *session.Storage){
		"egress not acknowledged": func(_ *testing.T, b *branchDispatch, _ *session.Storage) { b.cfg.Jules.EgressAcknowledgedRepos = nil },
		"concurrency cap": func(t *testing.T, b *branchDispatch, st *session.Storage) {
			b.cfg.Jules.MaxConcurrentJulesSessions = 1
			seedOtherJulesSession(t, st, false)
		},
		"daily cap": func(t *testing.T, b *branchDispatch, st *session.Storage) {
			b.cfg.Jules.MaxJulesSessionsPerDay = 1
			seedOtherJulesSession(t, st, true)
		},
		"blocked": func(_ *testing.T, b *branchDispatch, _ *session.Storage) { b.guard.hasBlockers = true },
		"not startable": func(_ *testing.T, b *branchDispatch, _ *session.Storage) {
			b.guard.startableErr = errors.New("plan not approved")
		},
	}
	for name, reject := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := &branchDispatch{}
			_, sessions, err := b.run(t, func(st *session.Storage) { reject(t, b, st) })

			require.Error(t, err)
			assert.Empty(t, b.created, "guard %q must run before branch creation", name)
			assert.Zero(t, b.client.CallCount())
			assert.Zero(t, sessions)
		})
	}
}

// seedOtherJulesSession records another item's Jules session, counting against
// the daily cap and, while not ended, the concurrency cap.
func seedOtherJulesSession(t *testing.T, storage *session.Storage, ended bool) {
	t.Helper()
	other := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "other item")
	row, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: other.ID, SessionUUID: "jules-sessions/other", SessionRole: instance.SessionRoleJulesWork,
	})
	require.NoError(t, err)
	if ended {
		require.NoError(t, storage.UpdateItemSessionEndedWithReason(t.Context(), row.ID, time.Now(), "completed"))
	}
}

// The caps are released while GitHub is called, so they are read again after.
func TestDispatchToJules_should_RejectByCap_When_AnotherDispatchFillsItDuringBranchCreation(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	item := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "cap recheck item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	cfg.Jules.MaxConcurrentJulesSessions = 1
	client := &svctest.FakeJulesSessionCreator{}
	svc := NewJulesDispatchService(storage, &fakeJulesTransitionGuard{}, client, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return cfg })
	svc.SetBranchCreator(func(context.Context, githubpkg.RepoRef, string) (bool, error) {
		seedOtherJulesSession(t, storage, false)
		return true, nil
	})
	req, err := NewJulesDispatchRequest(item.ID, "jules/item", "do it")
	require.NoError(t, err)
	req.CreateBranchIfMissing = true

	_, err = svc.DispatchToJules(t.Context(), item, req)

	require.ErrorIs(t, err, errJulesConcurrencyCapReached)
	assert.Zero(t, client.CallCount())
}

func TestDispatchToJules_should_RejectBeforeBilling_When_ConsentIsRevokedDuringBranchCreation(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	item := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "consent recheck item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	client := &svctest.FakeJulesSessionCreator{}
	svc := NewJulesDispatchService(storage, &fakeJulesTransitionGuard{}, client, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return cfg })
	svc.SetBranchCreator(func(context.Context, githubpkg.RepoRef, string) (bool, error) {
		cfg.Jules.EgressAcknowledgedRepos = nil
		return true, nil
	})
	req, err := NewJulesDispatchRequest(item.ID, "jules/item", "do it")
	require.NoError(t, err)
	req.CreateBranchIfMissing = true

	_, err = svc.DispatchToJules(t.Context(), item, req)

	require.ErrorIs(t, err, ErrJulesEgressNotAcknowledged)
	assert.Zero(t, client.CallCount())
}

// The handler's copy can predate a spawn that ReserveStart waited for.
func TestDispatchToJules_should_UseTheStoredItem_When_CallerCopyIsStale(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	item := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "stale copy item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	guard := &fakeJulesTransitionGuard{}
	svc := NewJulesDispatchService(storage, guard, &svctest.FakeJulesSessionCreator{}, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return cfg })
	req, err := NewJulesDispatchRequest(item.ID, "main", "do it")
	require.NoError(t, err)
	stale := *item
	stale.Status = "in_progress"

	_, err = svc.DispatchToJules(t.Context(), &stale, req)

	require.NoError(t, err)
	assert.Len(t, guard.transitionCalls, 1, "the stored item is ready, so it must be transitioned")
}

func TestDispatchToJules_should_RejectBeforeBilling_When_RepositoryChangesDuringBranchCreation(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	item := svctest.CreateTestJulesReadyItem(t, t.Context(), storage, "repo change item")
	cfg := svctest.NewTestJulesConfig(item.RepoPath)
	client := &svctest.FakeJulesSessionCreator{}
	svc := NewJulesDispatchService(storage, &fakeJulesTransitionGuard{}, client, svctest.NewTestJulesSourceRegistry(), func() *config.Config { return cfg })
	svc.SetBranchCreator(func(context.Context, githubpkg.RepoRef, string) (bool, error) {
		other := t.TempDir()
		cfg.Jules.EgressAcknowledgedRepos = append(cfg.Jules.EgressAcknowledgedRepos, other)
		_, err := storage.UpdateBacklogItem(t.Context(), item.ID, backlogdto.BacklogItemUpdate{RepoPath: &other}, nil)
		assert.NoError(t, err)
		return true, nil
	})
	req, err := NewJulesDispatchRequest(item.ID, "jules/item", "do it")
	require.NoError(t, err)
	req.CreateBranchIfMissing = true

	_, err = svc.DispatchToJules(t.Context(), item, req)

	require.ErrorContains(t, err, "repository changed")
	assert.ErrorContains(t, err, "branch jules/item was created")
	assert.Zero(t, client.CallCount())
}

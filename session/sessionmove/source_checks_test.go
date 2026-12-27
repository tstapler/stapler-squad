package sessionmove

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// neverPeer fails the test if the source reaches out to the target.
type neverPeer struct {
	PeerClient
	t *testing.T
}

func (p neverPeer) Prepare(context.Context, movespec.HostID, PrepareRequest) (PrepareResponse, error) {
	p.t.Error("a session the source refuses must never be offered to the target")
	return PrepareResponse{}, nil
}

func checkStatus(checks []Check, id string) (string, bool) {
	for _, c := range checks {
		if c.ID == id {
			return c.Status, true
		}
	}
	return "", false
}

func TestDryRun_should_RefuseWithoutAskingTheTarget_When_SessionIsADirectorySession(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Projection.Branch = ""
	a.session.info.Projection.SessionType = string(domain.SessionTypeDirectory)
	a.svc.Peers = neverPeer{t: t}

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

	require.NoError(t, err)
	assert.True(t, resp.Blocking())
	status, ok := checkStatus(resp.Checks, CheckBranchPresent)
	require.True(t, ok)
	assert.Equal(t, CheckFail, status)
}

func TestDryRun_should_ReportRepoIdentityUnavailable_When_TheRepoHasNoGitHubIdentity(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*SessionInfo){
		"no owner": func(i *SessionInfo) { i.RepoOwner = "" },
		"no name":  func(i *SessionInfo) { i.RepoName = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := movePair(t, nil)
			mutate(&a.session.info)
			a.svc.Peers = neverPeer{t: t}

			resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

			require.NoError(t, err)
			status, ok := checkStatus(resp.Checks, CheckRepoIdentityPresent)
			require.True(t, ok)
			assert.Equal(t, CheckFail, status)
			assert.True(t, resp.Blocking())
		})
	}
}

func TestDryRun_should_IncludeSourceChecksAheadOfTheTargets_When_SessionIsMovable(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

	require.NoError(t, err)
	assert.False(t, resp.Blocking())
	for _, id := range []string{CheckBranchPresent, CheckRepoIdentityPresent} {
		status, ok := checkStatus(resp.Checks, id)
		require.True(t, ok, id)
		assert.Equal(t, CheckPass, status, id)
	}
}

func TestStartMove_should_RefuseAndCreateNoMove_When_SessionIsNotMovable(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Projection.Branch = ""
	a.svc.Peers = neverPeer{t: t}

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.ErrorIs(t, err, ErrNotMovable)
	assert.Empty(t, id)
	moves, lerr := a.store.ListNonTerminalMoves(context.Background())
	require.NoError(t, lerr)
	assert.Empty(t, moves)
}

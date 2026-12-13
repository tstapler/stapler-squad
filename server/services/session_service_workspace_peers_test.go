package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/workspacepeers"
)

// addTestPeer creates a peer session sharing repoPath's workspace, with a goal set, for
// use by the workspace-peers-nudge tests below.
func addTestPeer(t *testing.T, storage *session.Storage, repoPath string) {
	t.Helper()
	peer := instance.NewWithData(fields.Data{
		Title: "peer-session", UUID: "peer-uuid", Path: repoPath, Branch: "main",
		Status: domain.Active, Program: "claude", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	require.NoError(t, storage.AddInstance(peer))
	_, err := storage.SetSessionGoal(t.Context(), "peer-uuid", "fix the widget loader", sessiongoal.GoalStatusWorking, nil, "", "")
	require.NoError(t, err)
	require.NoError(t, workspacepeers.New(storage).SetSessionGoalWorkspaceKey(t.Context(), "peer-uuid", peer.WorkspaceKey()))
}

// TestSessionServiceWorkspacePeersBlockFor_should_IncludePeerNudge_When_FlagEnabledAndPeerExists
// covers AC0/AC1 for the regular CreateSession RPC path (as opposed to BacklogService's
// initialPromptFor, covered separately in backlog_service_workspace_peers_test.go): the nudge
// is opt-in via the workspacePeersNudgeFlagName feature flag.
func TestSessionServiceWorkspacePeersBlockFor_should_IncludePeerNudge_When_FlagEnabledAndPeerExists(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.WorkspacePeersNudgeFlagName, true))

	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)

	storage := svctest.CreateTestStorage(t)
	svc := NewSessionService(storage, events.NewEventBus(10))
	t.Cleanup(func() { svc.Shutdown() })

	addTestPeer(t, storage, repoPath)

	block := svc.workspacePeersBlockFor(t.Context(), repoPath)

	assert.Contains(t, block, "Other Active Sessions In This Workspace")
	assert.Contains(t, block, "peer-session")
	assert.Contains(t, block, "fix the widget loader")
}

// TestSessionServiceWorkspacePeersBlockFor_should_OmitPeerNudge_When_FlagDisabledByDefault
// covers AC0: the nudge must not appear by default even when a peer exists, since the flag
// defaults to off/unset.
func TestSessionServiceWorkspacePeersBlockFor_should_OmitPeerNudge_When_FlagDisabledByDefault(t *testing.T) {
	svctest.WithIsolatedStateDir(t)

	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)

	storage := svctest.CreateTestStorage(t)
	svc := NewSessionService(storage, events.NewEventBus(10))
	t.Cleanup(func() { svc.Shutdown() })

	addTestPeer(t, storage, repoPath)

	assert.Empty(t, svc.workspacePeersBlockFor(t.Context(), repoPath))
}

func TestSessionServiceWorkspacePeersBlockFor_should_ReturnEmpty_When_NoPeersExist(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.WorkspacePeersNudgeFlagName, true))

	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)

	storage := svctest.CreateTestStorage(t)
	svc := NewSessionService(storage, events.NewEventBus(10))
	t.Cleanup(func() { svc.Shutdown() })

	assert.Empty(t, svc.workspacePeersBlockFor(t.Context(), repoPath))
}

func TestSessionServiceWorkspacePeersBlockFor_should_ReturnEmpty_When_RepoPathIsEmpty(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewSessionService(storage, events.NewEventBus(10))
	t.Cleanup(func() { svc.Shutdown() })

	assert.Empty(t, svc.workspacePeersBlockFor(t.Context(), ""))
}

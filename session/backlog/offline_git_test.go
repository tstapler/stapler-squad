package backlog

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/git"
)

// refusedRemotes records the repo paths go-git tried to reach over the network.
var refusedRemotes sync.Map

var errTestsAreOffline = errors.New("network git remotes are disabled in tests")

type offlineTransport struct{}

func (offlineTransport) NewUploadPackSession(ep *transport.Endpoint, _ transport.AuthMethod) (transport.UploadPackSession, error) {
	refusedRemotes.Store(ep.Path, true)
	return nil, errTestsAreOffline
}

func (offlineTransport) NewReceivePackSession(ep *transport.Endpoint, _ transport.AuthMethod) (transport.ReceivePackSession, error) {
	refusedRemotes.Store(ep.Path, true)
	return nil, errTestsAreOffline
}

// Fixtures give repos a github.com origin so they parse as that repo, and
// production code fetches origin. Unblocked, that cloned the real repository and
// outran the package test timeout under -race.
func TestMain(m *testing.M) {
	for _, protocol := range []string{"http", "https", "ssh", "git"} {
		client.InstallProtocol(protocol, offlineTransport{})
	}
	if err := os.Setenv("GIT_ALLOW_PROTOCOL", "file"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestGitTransports_should_BeStubbed_When_RemoteIsGitHub(t *testing.T) {
	t.Parallel()
	endpoint, err := transport.NewEndpoint("https://github.com/tstapler/stapler-squad.git")
	require.NoError(t, err)
	transportClient, err := client.NewClient(endpoint)
	require.NoError(t, err)

	_, err = transportClient.NewUploadPackSession(endpoint, nil)

	assert.ErrorIs(t, err, errTestsAreOffline)
}

func TestGitHubOriginIsNeverFetchedOverTheNetwork(t *testing.T) {
	t.Parallel()
	repoPath, mainSHA := setupBounceMainRepo(t)
	addOrigin(t, repoPath, "tstapler/offline-guard")

	onMain, err := git.IsCommitOnMain(repoPath, "main", mainSHA)

	require.NoError(t, err)
	assert.True(t, onMain, "a failed fetch falls back to local main")
	_, refused := refusedRemotes.Load("/tstapler/offline-guard.git")
	assert.True(t, refused, "go-git must be stopped before it dials")

	out, err := safeexec.CommandContext(context.Background(), "git", "-C", repoPath, "fetch", "origin").CombinedOutput()
	require.Error(t, err)
	assert.Contains(t, string(out), "not allowed", "the git CLI must be stopped too")
}

package backlog

import (
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport"
	gitclient "github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errOfflineGit = errors.New("remote git is stubbed out in tests")

// offlineGit stands in for every network git transport in this test binary:
// fixtures name real GitHub repositories so owner/repo resolves, and
// IsCommitOnMain would otherwise fetch them.
type offlineGit struct{}

func (offlineGit) NewUploadPackSession(*transport.Endpoint, transport.AuthMethod) (transport.UploadPackSession, error) {
	return nil, errOfflineGit
}

func (offlineGit) NewReceivePackSession(*transport.Endpoint, transport.AuthMethod) (transport.ReceivePackSession, error) {
	return nil, errOfflineGit
}

func init() { //nolint:gochecknoinits // must precede every parallel test's first fetch
	for _, scheme := range []string{"https", "http", "ssh", "git"} {
		gitclient.InstallProtocol(scheme, offlineGit{})
	}
}

func TestGitTransports_should_BeStubbed_When_RemoteIsGitHub(t *testing.T) {
	t.Parallel()
	endpoint, err := transport.NewEndpoint("https://github.com/tstapler/stapler-squad.git")
	require.NoError(t, err)
	client, err := gitclient.NewClient(endpoint)
	require.NoError(t, err)

	_, err = client.NewUploadPackSession(endpoint, nil)

	assert.ErrorIs(t, err, errOfflineGit)
}

package sessioncreate

import (
	"context"
	"errors"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/repopath"
)

type resolveCall struct {
	url   string
	hosts []string
}

// fakeResolver records every resolution; cloneDir == "" makes it fail.
type fakeResolver struct {
	calls    []resolveCall
	cloneDir string
}

func (r *fakeResolver) install(f *fixture) {
	f.deps.GitHubResolver = func() GitHubResolver {
		return func(_ context.Context, url string, hosts []string) (string, *repopath.GitHubRef, error) {
			r.calls = append(r.calls, resolveCall{url: url, hosts: slices.Clone(hosts)})
			if r.cloneDir == "" {
				return "", nil, errors.New("repository not found")
			}
			return r.cloneDir, &repopath.GitHubRef{Owner: "o", Repo: "r"}, nil
		}
	}
}

// createFromURL runs CreateSession and its pipeline (the fixture's Track is
// synchronous) and returns the instance it built.
func createFromURL(t *testing.T, f *fixture, title, url string) *instance.Instance {
	t.Helper()
	var created *instance.Instance
	f.deps.IndexForDelivery = func(i *instance.Instance) { created = i }
	_, err := f.handler().CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: title, Path: url, Program: f.agent,
	}))
	require.NoError(t, err)
	require.NotNil(t, created)
	t.Cleanup(func() { destroy(t, created) })
	return created
}

// reload rebuilds the instance from its stored row, as a server restart does.
func reload(t *testing.T, f *fixture, title string) *instance.Instance {
	t.Helper()
	data, err := f.storage.FindInstanceDataByID(title)
	require.NoError(t, err)
	data.TmuxServerSocket = f.socket // not a stored column; keeps the test off the default server
	inst, err := instance.FromInstanceDataDeferred(*data)
	require.NoError(t, err)
	t.Cleanup(func() { destroy(t, inst) })
	return inst
}

func destroy(t *testing.T, inst *instance.Instance) {
	inst.Driver().Stop()
	if inst.Started() {
		if err := inst.ForceDestroy(); err != nil {
			t.Logf("destroy %s: %v", inst.Title, err)
		}
	}
	inst.Driver().Join()
}

func retry(t *testing.T, f *fixture, inst *instance.Instance) {
	t.Helper()
	f.deps.FindLive = func(string) *instance.Instance { return inst }
	_, err := f.handler().RetrySessionCreation(context.Background(),
		connect.NewRequest(&sessionv1.RetrySessionCreationRequest{Id: inst.Title}))
	require.NoError(t, err)
}

func TestRetrySessionCreation_should_ResolveTheURLAgain_When_TheCloneNeverResolved(t *testing.T) {
	t.Parallel()
	const url = "https://github.com/o/r"
	for name, restart := range map[string]bool{"same process": false, "after a restart": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			resolver := &fakeResolver{}
			resolver.install(f)
			title := "retry-url-restart-" + map[bool]string{false: "no", true: "yes"}[restart]
			inst := createFromURL(t, f, title, url)
			require.Equal(t, "GitHubResolutionError", inst.FailureReason())
			if restart {
				inst = reload(t, f, title)
			}
			repo := t.TempDir()
			svctest.InitGitRepoWithCommit(t, repo)
			resolver.cloneDir = repo

			retry(t, f, inst)

			require.Len(t, resolver.calls, 2)
			assert.Equal(t, url, resolver.calls[1].url)
			assert.Equal(t, domain.Active, domain.Status(inst.GetStatus()), inst.FailureReason())
			assert.Equal(t, repo, inst.Workspace().RepoRoot)
			assert.NotEmpty(t, inst.Workspace().WorktreeDir, "the deferred path starts a new worktree")
			data, err := f.storage.FindInstanceDataByID(title)
			require.NoError(t, err)
			assert.Equal(t, url, data.GitHubSourceRef)
			assert.Equal(t, repo, data.ClonedRepoPath)
		})
	}
}

func TestRetrySessionCreation_should_NotResolveAgain_When_TheCloneAlreadyResolved(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	resolver := &fakeResolver{cloneDir: t.TempDir()} // not a repository, so startup fails
	resolver.install(f)
	inst := createFromURL(t, f, "retry-after-clone", "https://github.com/o/r")
	require.Equal(t, domain.Failed, domain.Status(inst.GetStatus()))

	retry(t, f, reload(t, f, inst.Title))

	assert.Len(t, resolver.calls, 1)
}

// Not parallel: it edits the package's temp-HOME config.
func TestRetrySessionCreation_should_PassTheEnterpriseHosts_When_ResolvingAgain(t *testing.T) {
	const host = "ghe.retry.example.test"
	setHosts := func(hosts []config.GitHubEnterpriseHost) {
		require.NoError(t, config.UpdateConfig(func(c *config.Config) error {
			c.GitHubEnterpriseHosts = hosts
			return nil
		}))
	}
	setHosts([]config.GitHubEnterpriseHost{{Host: host}})
	t.Cleanup(func() { setHosts(nil) })
	f := newFixture(t)
	resolver := &fakeResolver{}
	resolver.install(f)
	inst := createFromURL(t, f, "retry-enterprise", "https://"+host+"/o/r")

	retry(t, f, reload(t, f, inst.Title))

	require.Len(t, resolver.calls, 2)
	assert.Equal(t, resolver.calls[0], resolver.calls[1])
	assert.Contains(t, resolver.calls[1].hosts, host)
}

func TestCreateSession_should_StoreNoURLSecrets_When_TheGitHubURLCarriesAQuery(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	resolver := &fakeResolver{}
	resolver.install(f)

	inst := createFromURL(t, f, "create-url-query", "https://github.com/o/r?access_token=sekret")

	data, err := f.storage.FindInstanceDataByID(inst.Title)
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/o/r", data.GitHubSourceRef)
	assert.NotContains(t, data.Path, "sekret")
	require.Len(t, resolver.calls, 1)
	assert.Equal(t, "https://github.com/o/r", resolver.calls[0].url)
}

// Not parallel: it edits the package-global host alias table.
func TestEnterpriseHosts_should_IncludeAliasSpelling_When_AliasConfigured(t *testing.T) {
	domain.SetHostAliases(map[string]string{"alias.ghe.example.test": "ghe.example.test"})
	t.Cleanup(func() { domain.SetHostAliases(nil) })
	f := newFixture(t)

	hosts := f.handler().EnterpriseHosts(&config.Config{
		GitHubEnterpriseHosts: []config.GitHubEnterpriseHost{{Host: "ghe.example.test"}},
	})

	assert.ElementsMatch(t, []string{"ghe.example.test", "alias.ghe.example.test"}, hosts)
}

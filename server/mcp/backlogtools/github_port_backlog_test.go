package backlogtools

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestVerifyGitHubRefExists_should_RouteEachRefTypeToItsPortMethod(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		url  string
		want string
	}{
		"pr":     {"https://github.com/o/r/pull/272", "GetPR:272"},
		"issue":  {"https://github.com/o/r/issues/9", "GetIssue:github.com:9"},
		"commit": {"https://github.com/o/r/commit/abc123", "GetCommit:abc123"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := &mcptest.FakeGitHub{}
			ref, err := githubpkg.ParseGitHubRef(tc.url)
			require.NoError(t, err)

			require.NoError(t, (&backlogHandlers{github: fake}).verifyGitHubRefExists(context.Background(), ref))

			assert.Equal(t, []string{tc.want}, fake.Recorded())
		})
	}
}

func TestVerifyGitHubRefExists_should_FailUnavailable_When_GitHubAbsent(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"https://github.com/o/r/pull/1", "https://github.com/o/r/issues/1", "https://github.com/o/r/commit/abc123"} {
		ref, err := githubpkg.ParseGitHubRef(url)
		require.NoError(t, err)

		err = (&backlogHandlers{}).verifyGitHubRefExists(context.Background(), ref)

		assert.ErrorIs(t, err, mcpkit.ErrGitHubUnavailable, url)
	}
}

func TestCallerGitHubLogin_should_AskPortForHost(t *testing.T) {
	t.Parallel()
	fake := &mcptest.FakeGitHub{Login: "tstapler"}

	got, err := (&backlogHandlers{github: fake}).callerGitHubLogin(context.Background(), "ghe.example.com")

	require.NoError(t, err)
	assert.Equal(t, "tstapler", got)
	assert.Equal(t, []string{"GetCurrentUserLogin:ghe.example.com"}, fake.Recorded())
}

func TestCallerGitHubLogin_should_FailUnavailable_When_GitHubAbsent(t *testing.T) {
	t.Parallel()
	_, err := (&backlogHandlers{}).callerGitHubLogin(context.Background(), "")
	assert.ErrorIs(t, err, mcpkit.ErrGitHubUnavailable)
}

func TestVerifyPR_should_UseInjectedPortAndMapResult(t *testing.T) {
	t.Parallel()
	fake := &mcptest.FakeGitHub{Info: &githubpkg.PRInfo{HeadRef: "feat", State: "OPEN", Author: "tstapler"}}
	h := &backlogHandlers{github: fake}

	v, err := h.verifyPR(context.Background(), mcptest.MustRepoRef(t, "o", "r"), 7, "feat")

	require.NoError(t, err)
	assert.True(t, v.Exists)
	assert.True(t, v.Matched)
	assert.Equal(t, "tstapler", v.Author)
	assert.Equal(t, []string{"GetPRByNumber:7"}, fake.Recorded())
}

func TestVerifyPR_should_ReportNoPR_When_PortReturnsErrNoPR(t *testing.T) {
	t.Parallel()
	fake := &mcptest.FakeGitHub{Err: githubpkg.ErrNoPR}

	v, err := (&backlogHandlers{github: fake}).verifyPR(context.Background(), mcptest.MustRepoRef(t, "o", "r"), 7, "feat")

	require.NoError(t, err)
	assert.False(t, v.Exists)
}

func TestReportDuplicate_should_ReportPermanentUnavailable_When_GitHubAbsent(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	item, sessionUUID := mcptest.SetupReportDuplicateFixture(t, storage, domain.BacklogStatusInProgress)
	h := &backlogHandlers{storage: storage}

	res, err := h.reportDuplicate(mcpkit.WithSessionUUID(context.Background(), sessionUUID), mcptest.MakeToolReq(map[string]interface{}{
		"item_id":       item.ID,
		"duplicate_ref": "https://github.com/o/r/pull/272",
		"reason":        "same fix already merged in that PR",
	}))

	require.NoError(t, err)
	got := mcptest.ParseResult(t, res)
	assert.Equal(t, mcpkit.ErrUnavailable, mcptest.ResultErrField(got, "code"))
	msg := mcptest.ResultErrField(got, "message")
	assert.Contains(t, msg, "not transient")
	assert.NotContains(t, msg, "retry:")
}

func TestVerifyPR_should_ReturnTransientError_When_GitHubAbsent(t *testing.T) {
	t.Parallel()
	v, err := (&backlogHandlers{}).verifyPR(context.Background(), mcptest.MustRepoRef(t, "o", "r"), 7, "feat")

	assert.True(t, errors.Is(err, mcpkit.ErrGitHubUnavailable))
	assert.Equal(t, mcpkit.PRVerification{}, v)
}

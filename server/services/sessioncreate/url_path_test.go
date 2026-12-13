package sessioncreate

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestSanitizeGitHubSource(t *testing.T) {
	t.Parallel()
	hosts := []string{"ghe.example.test"}
	for input, want := range map[string]string{
		" https://github.com/o/r ":                 "https://github.com/o/r",
		"https://github.com/o/r?x=1":               "https://github.com/o/r",
		"https://github.com/o/r#readme":            "https://github.com/o/r",
		"https://github.com/o/r/pull/5/files#diff": "https://github.com/o/r/pull/5/files",
		"https://github.com/o/r/tree/fix#12":       "https://github.com/o/r/tree/fix#12",
		"https://github.com/o/r/tree/main?x=1":     "https://github.com/o/r/tree/main",
		"https://ghe.example.test/o/r#readme":      "https://ghe.example.test/o/r",
		"https://ghe.example.test/o/r/tree/a#b":    "https://ghe.example.test/o/r/tree/a#b",
		"o/r":                                      "o/r",
		"o/r#readme":                               "o/r",
		"o/r:fix#12":                               "o/r:fix#12",
		"o/r:#12":                                  "o/r:#12",
		"o/r:main?x=1":                             "o/r:main",
	} {
		assert.Equal(t, want, sanitizeGitHubSource(input, hosts), "input %q", input)
	}
}

// Not parallel: it captures the default logger.
func TestCreateSession_should_ResolveTheRepositoryURL_When_ItHasAPercentOrASuffix(t *testing.T) {
	for name, tc := range map[string]struct{ path, source string }{
		"percent in a branch": {"https://github.com/o/r/tree/100%-done", "https://github.com/o/r/tree/100%-done"},
		"PR comment anchor":   {"https://github.com/o/r/pull/5#issuecomment-123", "https://github.com/o/r/pull/5"},
		"PR review anchor":    {"https://github.com/o/r/pull/5#discussion_r1", "https://github.com/o/r/pull/5"},
		"PR query":            {"https://github.com/o/r/pull/5?w=1", "https://github.com/o/r/pull/5"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			resolver := &fakeResolver{}
			resolver.install(f)
			logs := svctest.CaptureLogs(t)

			inst := createFromURL(t, f, "recognized-url", tc.path)

			require.Len(t, resolver.calls, 1)
			assert.Equal(t, tc.source, resolver.calls[0].url)
			data, err := f.storage.FindInstanceDataByID(inst.Title)
			require.NoError(t, err)
			assert.Equal(t, tc.source, data.GitHubSourceRef)
			assert.Contains(t, logs.String(), tc.source)
			if suffix := strings.TrimPrefix(tc.path, tc.source); suffix != "" {
				assert.NotContains(t, data.Path, suffix)
				assert.NotContains(t, logs.String(), suffix)
			}
		})
	}
}

// Not parallel: it changes the working directory, so a path taken as local
// cannot write into the source tree, and it captures the default logger.
func TestCreateSession_should_RefuseAWebAddressThatIsNotARepositoryURL(t *testing.T) {
	const secret = "ghp_FAKEtoken0000"
	for name, path := range map[string]string{
		"userinfo":             "https://x-access-token:" + secret + "@github.com/o/r",
		"userinfo user only":   "https://" + secret + "@github.com/o/r",
		"userinfo upper case":  "HTTPS://user:" + secret + "@github.com/o/r",
		"unparseable":          "https://user:%zz" + secret + "@github.com/o/r",
		"other site":           "https://example.com/a/b/c?token=" + secret,
		"file URL":             " http://github.com/o/r/blob/main/f.go?token=" + secret,
		"userinfo on a PR":     "https://" + secret + "@github.com/o/r/pull/5#x",
		"userinfo on a branch": "https://u:" + secret + "@github.com/o/r/tree/100%-done",
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			f := newFixture(t)
			resolver := &fakeResolver{}
			resolver.install(f)
			f.deps.IndexForDelivery = func(i *instance.Instance) { t.Cleanup(func() { destroy(t, i) }) }
			logs := svctest.CaptureLogs(t)
			log.Info("capture probe")

			_, err := f.handler().CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
				Title: "refused", Path: path, Program: f.agent,
				SessionType: sessionv1.SessionType_SESSION_TYPE_DIRECTORY, CreateIfMissing: true,
			}))

			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			assert.NotContains(t, err.Error(), secret)
			assert.Contains(t, logs.String(), "capture probe")
			assert.NotContains(t, logs.String(), secret)
			stored, listErr := f.storage.ListInstanceData()
			require.NoError(t, listErr)
			assert.Empty(t, stored)
			assert.Empty(t, resolver.calls)
		})
	}
}

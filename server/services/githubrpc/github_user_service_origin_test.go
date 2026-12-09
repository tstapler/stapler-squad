package githubrpc

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	gh "github.com/tstapler/stapler-squad/github"
)

type stubWire struct{ reached atomic.Int32 }

func (s *stubWire) RoundTrip(*http.Request) (*http.Response, error) {
	s.reached.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"login":"octocat"}`)),
	}, nil
}

// enableAdmissionWithExhaustedCore turns priority admission on and drops the
// core quota below the background headroom, so only an interactive-tagged
// request is admitted.
func enableAdmissionWithExhaustedCore(t *testing.T) *stubWire {
	t.Helper()
	gh.ResetRateLimiterForTest(t)
	cfg := config.LoadConfig()
	require.NoError(t, cfg.SetFeatureFlag("github:priority-admission-control", true))
	gh.ResetPriorityAdmissionFlagCacheForTest()
	t.Cleanup(func() {
		_ = config.LoadConfig().SetFeatureFlag("github:priority-admission-control", false)
		gh.ResetPriorityAdmissionFlagCacheForTest()
	})
	gh.DefaultRateLimiter.Update(&http.Response{StatusCode: http.StatusOK, Header: http.Header{
		"X-Ratelimit-Resource":  []string{"core"},
		"X-Ratelimit-Remaining": []string{"100"},
		"X-Ratelimit-Limit":     []string{"5000"},
		"X-Ratelimit-Reset":     []string{"9999999999"},
	}})
	wire := &stubWire{}
	t.Cleanup(gh.SetGHHTTPBaseTransportForTest(wire))
	return wire
}

func TestAddGitHubAccountWithToken_should_TagInteractive_When_CoreQuotaBelowHeadroom(t *testing.T) {
	wire := enableAdmissionWithExhaustedCore(t)
	svc := newTestGitHubUserService(t)

	_, err := svc.AddGitHubAccountWithToken(context.Background(),
		connect.NewRequest(&sessionv1.AddGitHubAccountWithTokenRequest{Token: "ghp_test"}))
	require.NoError(t, err, "background-tagged validation would be shed by admission control")
	assert.Positive(t, wire.reached.Load())
}

func TestAddGitHubAccountFromCLI_should_TagInteractive_When_CoreQuotaBelowHeadroom(t *testing.T) {
	wire := enableAdmissionWithExhaustedCore(t)
	svc := newTestGitHubUserService(t)

	_, err := svc.AddGitHubAccountFromCLI(context.Background(),
		connect.NewRequest(&sessionv1.AddGitHubAccountFromCLIRequest{Host: "github.com"}))
	require.NoError(t, err, "background-tagged validation would be shed by admission control")
	assert.Positive(t, wire.reached.Load())
}

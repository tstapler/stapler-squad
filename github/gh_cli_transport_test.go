package github

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type recordingRT struct{ called bool }

func (r *recordingRT) RoundTrip(*http.Request) (*http.Response, error) {
	r.called = true
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestGHCLIRoundTripper_should_RunGHAPI_When_DelegatedToken(t *testing.T) {
	t.Parallel()
	var gotArgs []string
	next := &recordingRT{}
	rt := &ghCLIRoundTripper{next: next, allowHost: func(string) bool { return true }, run: func(_ context.Context, args []string, _ []byte) ([]byte, error) {
		gotArgs = args
		return []byte("HTTP/2.0 200 OK\r\nContent-Type: application/json\r\n\r\n{\"login\":\"octocat\"}"), nil
	}}
	req, _ := http.NewRequest(http.MethodGet, "https://git.netflix.net/api/v3/user?x=1", nil)
	req.Header.Set("Authorization", ghCLIBearer)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := rt.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	b, _ := io.ReadAll(resp.Body)
	if string(b) != `{"login":"octocat"}` || next.called {
		t.Fatalf("body=%q nextCalled=%v", b, next.called)
	}
	want := "api -i --hostname git.netflix.net -X GET -H Accept: application/vnd.github+json -- user?x=1"
	if got := strings.Join(gotArgs, " "); got != want {
		t.Fatalf("args = %q, want %q", got, want)
	}
}

func TestGHCLIRoundTripper_should_ReturnErrorStatusResponse_When_GHExitsNonZero(t *testing.T) {
	t.Parallel()
	rt := &ghCLIRoundTripper{next: &recordingRT{}, allowHost: func(string) bool { return true }, run: func(context.Context, []string, []byte) ([]byte, error) {
		return []byte("HTTP/2.0 404 Not Found\r\n\r\n{}"), io.ErrUnexpectedEOF
	}}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/a/b", nil)
	req.Header.Set("Authorization", ghCLIBearer)
	resp, err := rt.RoundTrip(req)
	if err != nil || resp.StatusCode != 404 {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
}

func TestGHCLIRoundTripper_should_PassThrough_When_OtherToken(t *testing.T) {
	t.Parallel()
	next := &recordingRT{}
	rt := &ghCLIRoundTripper{next: next}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "Bearer ghp_real")
	if _, err := rt.RoundTrip(req); err != nil || !next.called {
		t.Fatalf("err=%v nextCalled=%v", err, next.called)
	}
}

func TestGHAPIArgs_should_MapGraphQLAndGitHubCom(t *testing.T) {
	t.Parallel()
	r1, _ := http.NewRequest(http.MethodPost, "https://git.netflix.net/api/graphql", nil)
	if got := strings.Join(ghAPIArgs(r1, true), " "); !strings.HasSuffix(got, "--input - -- graphql") || !strings.Contains(got, "--hostname git.netflix.net") {
		t.Fatalf("ghes graphql args = %q", got)
	}
	r2, _ := http.NewRequest(http.MethodPost, "https://api.github.com/graphql", nil)
	if got := strings.Join(ghAPIArgs(r2, false), " "); !strings.Contains(got, "--hostname github.com") || !strings.HasSuffix(got, "-- graphql") {
		t.Fatalf("github.com graphql args = %q", got)
	}
}

func TestGHCLIRoundTripper_should_RefuseUnknownHost_When_DelegatedToken(t *testing.T) {
	t.Parallel()
	ran := false
	rt := &ghCLIRoundTripper{next: &recordingRT{}, allowHost: func(h string) bool { return h == "api.github.com" },
		run: func(context.Context, []string, []byte) ([]byte, error) { ran = true; return nil, nil }}
	req, _ := http.NewRequest(http.MethodGet, "https://evil.example.com/user", nil)
	req.Header.Set("Authorization", ghCLIBearer)
	if _, err := rt.RoundTrip(req); err == nil || ran {
		t.Fatalf("err=%v ran=%v, want refusal without running gh", err, ran)
	}
}

func TestKnownGHHost_should_RejectMalformedAndUnknown(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	resetKnownHostCache()
	t.Cleanup(resetKnownHostCache)
	for _, h := range []string{"", "-oops", "a b", "evil.example.com", "x/y"} {
		if knownGHHost(h) {
			t.Errorf("knownGHHost(%q) = true", h)
		}
	}
	if !knownGHHost("api.github.com") || !knownGHHost("github.com") {
		t.Error("github.com hosts must be allowed")
	}
}

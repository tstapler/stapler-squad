package github

import (
	"context"
	"github.com/tstapler/stapler-squad/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restTestServer(t *testing.T, graphQLStatus int) (*httptest.Server, *int) {
	t.Helper()
	graphQLCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "graphql"):
			graphQLCalls++
			w.WriteHeader(graphQLStatus)
			_, _ = w.Write([]byte("<html>502</html>"))
		case strings.HasSuffix(r.URL.Path, "search/issues"):
			if !strings.Contains(r.URL.Query().Get("q"), "author:octocat") {
				t.Errorf("unexpected search q=%q", r.URL.Query().Get("q"))
			}
			_, _ = w.Write([]byte(`{"items":[{"number":7,"title":"T","html_url":"https://h/o/r/pull/7","state":"open","draft":true,
				"updated_at":"2026-12-09T00:00:00Z","repository_url":"https://h/api/v3/repos/o/r","labels":[{"name":"bug"}]}]}`))
		case strings.HasSuffix(r.URL.Path, "repos/o/r/pulls/7"):
			_, _ = w.Write([]byte(`{"head":{"ref":"feat"},"base":{"ref":"main"},"additions":3,"mergeable":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &graphQLCalls
}

func newRESTTestCache() *UserPRCache {
	c := NewUserPRCache()
	c.ctx = context.Background()
	return c
}

func TestFetchUserPRs_should_FallBackToREST_When_GraphQLReturns5xx(t *testing.T) {
	srv, graphQLCalls := restTestServer(t, http.StatusBadGateway)
	defer SetGhBaseURLForTest(srv.URL + "/")()
	c := newRESTTestCache()

	for i := 0; i < 3; i++ {
		prs, err := c.fetchUserPRsForToken("github.com", "octocat", "tok")
		if err != nil || len(prs) != 1 {
			t.Fatalf("call %d: prs=%v err=%v", i, prs, err)
		}
		p := prs[0]
		if p.Owner != "o" || p.Repo != "r" || p.Number != 7 || p.HeadRef != "feat" || p.BaseRef != "main" ||
			!p.IsDraft || p.HasMergeConflict == nil || !*p.HasMergeConflict || len(p.Labels) != 1 {
			t.Fatalf("unexpected PR mapping: %+v", p)
		}
	}
	if *graphQLCalls != graphQLFailuresToPin {
		t.Fatalf("graphql calls = %d, want %d (pinned to REST after consecutive failures)", *graphQLCalls, graphQLFailuresToPin)
	}
}

func TestFetchUserPRs_should_UseRegisteredSource_When_HostHasOne(t *testing.T) {
	srv, graphQLCalls := restTestServer(t, http.StatusOK)
	defer SetGhBaseURLForTest(srv.URL + "/")()
	RegisterUserPRSource("registered.example", stubSource{})
	prs, err := newRESTTestCache().fetchUserPRsForToken("registered.example", "octocat", "tok")
	if err != nil || len(prs) != 1 || prs[0].Title != "from-source" {
		t.Fatalf("prs=%v err=%v", prs, err)
	}
	if *graphQLCalls != 0 {
		t.Fatal("GraphQL must not be called for a host with a registered source")
	}
}

type stubSource struct{}

func (stubSource) FetchUserPRs(context.Context, string, string) ([]UserPR, error) {
	return []UserPR{{Title: "from-source"}}, nil
}

func TestExternalUserPRSource_should_RunCommandFromConfigFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)
	script := filepath.Join(dir, "src.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"[{\\\"Number\\\":5,\\\"Title\\\":\\\"$STAPLER_SQUAD_PR_LOGIN\\\"}]\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSQ_TEST_SRC_DIR", dir)
	cfg := `{"ext.example":{"command":["$SSQ_TEST_SRC_DIR/src.sh"]}}`
	cfgDir, _ := configDirForTest()
	if err := os.WriteFile(filepath.Join(cfgDir, userPRSourcesFileName), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	src, ok := userPRSourceFor("ext.example")
	if !ok {
		t.Fatal("external source not found")
	}
	prs, err := src.FetchUserPRs(context.Background(), "ext.example", "octocat")
	if err != nil || len(prs) != 1 || prs[0].Title != "octocat" || prs[0].Host != "ext.example" {
		t.Fatalf("prs=%v err=%v", prs, err)
	}
}

func TestExpandSetEnv_should_LeaveUnsetReferencesAlone(t *testing.T) {
	t.Setenv("SSQ_TEST_SET", "/x")
	for in, want := range map[string]string{
		"$SSQ_TEST_SET/bin":            "/x/bin",
		"${SSQ_TEST_SET}/bin":          "/x/bin",
		"echo $SSQ_TEST_UNSET_VAR":     "echo $SSQ_TEST_UNSET_VAR",
		"echo ${SSQ_TEST_UNSET_VAR}":   "echo ${SSQ_TEST_UNSET_VAR}",
		`awk '{print $1}' "$$" cost $`: `awk '{print $1}' "$$" cost $`,
	} {
		if got := expandSetEnv(in); got != want {
			t.Errorf("expandSetEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func configDirForTest() (string, error) {
	dir, err := config.GetConfigDir()
	if err == nil {
		_ = os.MkdirAll(dir, 0o700)
	}
	return dir, err
}

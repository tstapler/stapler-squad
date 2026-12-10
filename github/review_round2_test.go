package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restServer(t *testing.T, search string, searchStatus int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "search/issues"):
			w.WriteHeader(searchStatus)
			_, _ = w.Write([]byte(search))
		case strings.Contains(r.URL.Path, "/pulls/"):
			_, _ = w.Write([]byte(`{"mergeable":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchUserPRsREST_should_SkipItemsWithoutRepositoryURL(t *testing.T) {
	srv := restServer(t, `{"items":[{"number":1,"repository_url":""},{"number":2,"repository_url":"x"},
		{"number":3,"html_url":"u","repository_url":"https://h/repos/o/r"}]}`, 200)
	defer SetGhBaseURLForTest(srv.URL + "/")()
	prs, err := newRESTTestCache().fetchUserPRsREST("github.com", "octocat", "tok")
	if err != nil || len(prs) != 1 || prs[0].Number != 3 {
		t.Fatalf("prs=%+v err=%v", prs, err)
	}
}

func TestFetchUserPRsREST_should_MapAuthAndRateLimitSentinels(t *testing.T) {
	for status, want := range map[int]error{401: errAccountUnauthorized, 403: errAccountUnauthorized, 429: errAccountRateLimited} {
		srv := restServer(t, `{}`, status)
		restore := SetGhBaseURLForTest(srv.URL + "/")
		ResetRateLimiterForTest(t)
		_, err := newRESTTestCache().fetchUserPRsREST("github.com", "octocat", "tok")
		restore()
		if !errors.Is(err, want) {
			t.Errorf("status %d: err=%v, want %v", status, err, want)
		}
	}
}

func TestRestDetailCache_should_NotCacheUnknownMergeable(t *testing.T) {
	var c restDetailCache
	c.put("k", restPullDetail{})
	if _, ok := c.get("k"); ok {
		t.Fatal("cached a detail with Mergeable == nil")
	}
	m := true
	c.put("k", restPullDetail{Mergeable: &m})
	if _, ok := c.get("k"); !ok {
		t.Fatal("known detail not cached")
	}
}

func TestFetchUserPRsREST_should_Paginate(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "search/issues") {
			_, _ = w.Write([]byte(`{"mergeable":true}`))
			return
		}
		pages++
		var items []string
		if r.URL.Query().Get("page") == "1" {
			for i := 0; i < restSearchPerPage; i++ {
				items = append(items, fmt.Sprintf(`{"number":%d,"html_url":"u%d","repository_url":"https://h/repos/o/r"}`, i+1, i))
			}
		} else {
			items = append(items, `{"number":999,"html_url":"last","repository_url":"https://h/repos/o/r"}`)
		}
		_, _ = w.Write([]byte(`{"items":[` + strings.Join(items, ",") + `]}`))
	}))
	defer srv.Close()
	defer SetGhBaseURLForTest(srv.URL + "/")()
	prs, err := newRESTTestCache().fetchUserPRsREST("github.com", "octocat", "tok")
	if err != nil || len(prs) != restSearchPerPage+1 || pages != 2 {
		t.Fatalf("len=%d pages=%d err=%v", len(prs), pages, err)
	}
}

func TestGraphQLFailure_should_PinOnlyAfterConsecutive5xx(t *testing.T) {
	c := newRESTTestCache()
	c.markGraphQLFailure("h")
	if c.graphQLIsBroken("h") {
		t.Fatal("pinned after a single failure")
	}
	c.markGraphQLHealthy("h")
	c.markGraphQLFailure("h")
	if c.graphQLIsBroken("h") {
		t.Fatal("success must reset the streak")
	}
	c.markGraphQLFailure("h")
	if !c.graphQLIsBroken("h") {
		t.Fatal("not pinned after consecutive failures")
	}
}

func TestExecUserPRSource_should_NotInheritTokensAndRedactStderr(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_secret")
	dir := t.TempDir()
	script := filepath.Join(dir, "s.sh")
	body := "#!/bin/sh\necho \"[{\\\"Title\\\":\\\"tok=$GH_TOKEN\\\"}]\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	prs, err := execUserPRSource{command: []string{script}}.FetchUserPRs(context.Background(), "h", "l")
	if err != nil || len(prs) != 1 || prs[0].Title != "tok=" {
		t.Fatalf("prs=%+v err=%v", prs, err)
	}
	fail := filepath.Join(dir, "f.sh")
	if err := os.WriteFile(fail, []byte("#!/bin/sh\necho 'Bearer ghp_x' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = execUserPRSource{command: []string{fail}}.FetchUserPRs(context.Background(), "h", "l")
	if err == nil || strings.Contains(err.Error(), "ghp_x") {
		t.Fatalf("err=%v, want redacted stderr", err)
	}
}

func TestGHCLIRoundTripper_should_RefusePlaceholders_AndEscapePath(t *testing.T) {
	t.Parallel()
	ran := false
	rt := &ghCLIRoundTripper{next: &recordingRT{}, allowHost: func(string) bool { return true },
		run: func(context.Context, []string, []byte) ([]byte, error) { ran = true; return nil, io.EOF }}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/{owner}/{repo}/pulls", nil)
	req.Header.Set("Authorization", ghCLIBearer)
	if _, err := rt.RoundTrip(req); err == nil || ran {
		t.Fatalf("err=%v ran=%v, want refusal", err, ran)
	}
	r2, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/o/r/contents/a%2Fb", nil)
	if got := strings.Join(ghAPIArgs(r2, false), " "); !strings.HasSuffix(got, "-- repos/o/r/contents/a%2Fb") {
		t.Fatalf("args = %q, want escaped path preserved", got)
	}
}

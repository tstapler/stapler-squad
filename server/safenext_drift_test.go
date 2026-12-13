package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/middleware"
)

// safeNextVectors is the union of the tables in server/auth/safenext_test.go and
// server/middleware/auth_test.go plus extra edge cases.
func safeNextVectors() []string {
	return []string{
		"", "evil", "/auth/local-login?code=c9", "/login", "/login/x", "/login?x=1", "%2Flogin",
		"/auth/status", "/auth", "//evil.example.test", `/\evil.example.test`, `/a\b`, "/a%5Cb",
		"/%2f%2fevil.example.test", "/a\r\nSet-Cookie: x=1", "/a\tb", "/a\x00b",
		"/" + strings.Repeat("a", 3000), "https://evil.example.test", "javascript:alert(1)",
		"/%252fLogin", "/%2561uth/status", "/x/../login", "/./login", "/%2e/login", "/x/%2e%2e/login",
		"/login#frag", "/auth#frag", "/login%23x", "/a/../auth/status", "/%6cogin?%", "/%6cogin?q=%zz",
		"/%2fauth?%2", "/%zz",
		"/sessions/abc?tab=diff", "/backlog?item=1", "/", "/Login", "/authx", "/search?q=100%",
		"/a//b", "/a%20b", "/%E2%82%AC", "/a?next=/login", "/a?x=%2F%2Fevil", "/loginx", "/Auth/x",
		"/a/%2e%2e/%2e%2e/login", "/%2e%2e/auth", "/a;b", "/a?x=\r\n", "/ ", "/a\u0085b",
		"/a#%", "/a?%zz#%", "/%ff",
	}
}

// acceptedByAuth runs vector through the exchange handler's next validation: an invalid code
// redirects to /login carrying the validated next, if it is not the root.
func acceptedByAuth(t *testing.T, mux http.Handler, vector string) string {
	t.Helper()
	q := url.Values{"code": {"bad"}, "next": {vector}}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/local-login?"+q.Encode(), nil))
	require.Equal(t, http.StatusFound, rec.Code)
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	return loc.Query().Get("next")
}

// acceptedByMiddleware runs vector as the request target of an unauthenticated navigation.
func acceptedByMiddleware(t *testing.T, vector string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// The Opaque URL bypasses the /login and /auth exemptions on purpose, so every vector reaches the redirect.
	req.URL = &url.URL{Opaque: vector}
	rec := httptest.NewRecorder()
	middleware.Auth(rejectNone{})(http.NotFoundHandler()).ServeHTTP(rec, req)
	require.Equal(t, http.StatusFound, rec.Code)
	loc, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	return loc.Query().Get("next")
}

type rejectNone struct{}

func (rejectNone) ValidateAuthSession(string) bool { return false }

func TestSafeNextPath_ShouldAgreeBetweenAuthAndMiddleware_When_SameVectorTableRun(t *testing.T) {
	t.Parallel()
	sessions := auth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	login := auth.NewLocalLogin(sessions, auth.NewLocalValidator(sessions, "tok"))
	mux := http.NewServeMux()
	auth.RegisterLocalLoginRoutes(mux, login, true)

	kept := 0
	for _, v := range safeNextVectors() {
		got := acceptedByAuth(t, mux, v)
		assert.Equal(t, got, acceptedByMiddleware(t, v), "vector %q", v)
		if got != "" {
			kept++
		}
	}
	assert.Positive(t, kept, "the table must include values both sides accept, or the comparison proves nothing")
}

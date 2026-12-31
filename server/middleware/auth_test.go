package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/session/hostclaim"
)

type rejectAllValidator struct{}

func (rejectAllValidator) ValidateAuthSession(string) bool { return false }

func serveThroughAuth(method, path string) (code int, reached bool) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	w := httptest.NewRecorder()
	Auth(rejectAllValidator{})(next).ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w.Code, reached
}

func TestAuth_should_AllowOnlySingleSegmentGenericWebhookPost(t *testing.T) {
	code, reached := serveThroughAuth(http.MethodPost, "/webhooks/stapler-squad")
	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, code)

	for _, request := range []struct{ method, path string }{
		{http.MethodPost, "/webhooks/"},
		{http.MethodPost, "/webhooks/stapler-squad/extra"},
		{http.MethodGet, "/webhooks/stapler-squad"},
		{http.MethodPost, "/webhooks/github"},
		{http.MethodPost, "/api/session.v1.SessionService/CreateWorkflow"},
	} {
		code, reached = serveThroughAuth(request.method, request.path)
		assert.False(t, reached, "%s %s must remain protected", request.method, request.path)
		assert.NotEqual(t, http.StatusOK, code)
	}
}
func TestAuth_should_ExemptOnlyPreLoginAssetPaths_When_NoSession(t *testing.T) {
	for _, tc := range []struct {
		path   string
		exempt bool
	}{
		{"/login", true},
		{"/_next/static/chunks/a-1.js", true},
		{"/auth/x", true},
		{"/health", true},
		{"/favicon.ico", true},
		{"/assets/a.js", false},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		assert.Equal(t, tc.exempt, isExempt(req), "isExempt(%s)", tc.path)
	}
}

func TestAuth_should_ExemptExactlyThePeerPairAndMovePaths_When_PeerHasNoPasskeySession(t *testing.T) {
	for _, path := range []string{
		"/internal/peer-pair",
		"/internal/session-move/prepare",
		"/internal/session-move/upload",
		"/internal/session-move/import",
		"/internal/session-move/activate",
		"/internal/session-move/abort",
		"/internal/session-move/status",
	} {
		_, reached := serveThroughAuth(http.MethodPost, path)
		assert.True(t, reached, "%s authenticates by v2 signature, not a passkey session", path)
	}
	// Exact entries only: a sibling or a trailing-segment path stays behind the passkey wall.
	for _, path := range []string{"/internal/session-move/", "/internal/session-move/prepare/x", "/internal/session-move/delete", "/internal/peer-pair/x"} {
		_, reached := serveThroughAuth(http.MethodPost, path)
		assert.False(t, reached, "%s must stay protected", path)
	}
}

func TestAuth_should_ExemptClaimGossipEndpoints_When_PeerHasNoPasskeySession(t *testing.T) {
	code, reached := serveThroughAuth(http.MethodPost, hostclaim.ClaimAdvertisementEndpointPath)
	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, code)

	code, reached = serveThroughAuth(http.MethodGet, hostclaim.ClaimLookupEndpointPath+"?url=https://github.com/o/r/issues/1")
	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, code)

	code, reached = serveThroughAuth(http.MethodGet, hostclaim.SessionFederationEndpointPath)
	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, code)
}

func TestAuth_should_RedirectToLogin_When_UnauthenticatedRequestHitsOtherInternalPath(t *testing.T) {
	code, reached := serveThroughAuth(http.MethodPost, "/internal/claim-advertisement/extra")
	assert.False(t, reached, "exemption must be exact-match, not a prefix")
	assert.Equal(t, http.StatusFound, code)
}

// --- self-authenticated paths (integration API on the remote listener) ---

type passkeyStub struct{}

func (passkeyStub) ValidateAuthSession(token string) bool { return token == "passkey-session" }

const selfAuthPrefix = "/api/integrations/webhooks/v1/"

func serveWithSelfAuth(match func(string) bool, r *http.Request) (code int, reached bool) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	w := httptest.NewRecorder()
	Auth(passkeyStub{}, WithSelfAuthenticatedPaths(match))(next).ServeHTTP(w, r)
	return w.Code, reached
}

func TestAuth_should_SkipPasskeyOnlyForMatchedCanonicalPaths_When_SelfAuthenticatedPathsConfigured(t *testing.T) {
	loose := func(p string) bool { return strings.HasPrefix(p, selfAuthPrefix) } // deliberately sloppy

	code, reached := serveWithSelfAuth(loose, httptest.NewRequest(http.MethodGet, selfAuthPrefix+"capability", nil))
	assert.True(t, reached, "a matched canonical path must reach its own authentication")
	assert.Equal(t, http.StatusOK, code)

	code, reached = serveWithSelfAuth(loose, httptest.NewRequest(http.MethodGet, "/api/other.v1.Service/Method", nil))
	assert.False(t, reached, "an unmatched API path still requires a passkey session")
	assert.Equal(t, http.StatusUnauthorized, code)

	for name, path := range map[string]string{
		"parent traversal": selfAuthPrefix + "capability/../../../session.v1.SessionService/DeleteSession",
		"dot segment":      selfAuthPrefix + "./capability",
		"double slash":     selfAuthPrefix + "/capability",
		"trailing slash":   selfAuthPrefix + "capability/",
	} {
		req := httptest.NewRequest(http.MethodGet, "/placeholder", nil)
		req.URL.Path = path
		_, reached := serveWithSelfAuth(loose, req)
		assert.False(t, reached, "%s must not be treated as the exempt route even by a sloppy matcher", name)
	}

	encoded := httptest.NewRequest(http.MethodGet, "/placeholder", nil)
	encoded.URL.Path = selfAuthPrefix + "../x"
	encoded.URL.RawPath = selfAuthPrefix + "%2e%2e/x"
	_, reached = serveWithSelfAuth(loose, encoded)
	assert.False(t, reached, "a path carrying special escaping is never exempt")
}

func TestAuth_should_HonourRoutesRegisteredAfterConstruction_When_MatcherIsLate(t *testing.T) {
	registered := false
	match := func(p string) bool { return registered && p == selfAuthPrefix+"capability" }
	req := func() *http.Request { return httptest.NewRequest(http.MethodGet, selfAuthPrefix+"capability", nil) }

	_, before := serveWithSelfAuth(match, req())
	registered = true
	_, after := serveWithSelfAuth(match, req())

	assert.False(t, before)
	assert.True(t, after)
}

func TestAuth_should_BehaveAsBefore_When_NoSelfAuthenticatedPathsConfigured(t *testing.T) {
	code, reached := serveThroughAuth(http.MethodGet, selfAuthPrefix+"capability")

	assert.False(t, reached)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestAuth_should_Return401WithoutCookieOrBearer_When_NudgeProcedurePathAndValidatorRejects(t *testing.T) {
	path := "/api" + sessionv1connect.GitHubUserServiceNudgeSessionForPRProcedure
	w := httptest.NewRecorder()
	reached := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
	Auth(rejectAllValidator{})(next).ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))

	assert.False(t, reached, "handler must not run without a valid session")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.JSONEq(t, `{"error":"unauthorized"}`, w.Body.String())
}

// Mirrors the vector table in server/auth/safenext_test.go.
func TestMiddlewareSafeNextPath_ShouldReturnRoot_When_VectorIsLoopInjectionOrOverlong(t *testing.T) {
	t.Parallel()
	vectors := []string{
		"", "evil", "/auth/local-login?code=c9", "/login", "/login/x", "/login?x=1", "%2Flogin",
		"/auth/status", "/auth", "//evil.example.test", `/\evil.example.test`, `/a\b`, "/a%5Cb",
		"/%2f%2fevil.example.test", "/a\r\nSet-Cookie: x=1", "/a\tb", "/a\x00b",
		"/" + strings.Repeat("a", 3000), "https://evil.example.test", "javascript:alert(1)",
		"/%252fLogin", "/%2561uth/status", "/x/../login", "/./login", "/%2e/login", "/x/%2e%2e/login",
		"/login#frag", "/auth#frag", "/login%23x", "/a/../auth/status", "/%6cogin?%", "/%6cogin?q=%zz",
		"/%2fauth?%2", "/%zz",
	}
	for _, v := range vectors {
		assert.Equal(t, "/", safeNextPath(v), "vector %q", v)
	}
	for _, ok := range []string{"/sessions/abc?tab=diff", "/backlog?item=1", "/", "/Login", "/authx", "/search?q=100%"} {
		assert.Equal(t, ok, safeNextPath(ok), ok)
	}
}

func TestAuthMiddleware_ShouldRedirectWithEncodedNext_When_NavigationHasNoCookie(t *testing.T) {
	t.Parallel()
	out := runAuth(t, liveValidator{}, httptest.NewRequest(http.MethodGet, "/sessions/abc?tab=diff&x=1", nil))
	assert.Equal(t, http.StatusFound, out.code)
	assert.Equal(t, "/login?next=%2Fsessions%2Fabc%3Ftab%3Ddiff%26x%3D1", out.loc)
}

func TestAuthMiddleware_ShouldRedirectToPlainLogin_When_NextIsRootOrUnsafe(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"/", "/x/../login", "/a%5Cb"} {
		out := runAuth(t, liveValidator{}, httptest.NewRequest(http.MethodGet, target, nil))
		assert.Equal(t, http.StatusFound, out.code, target)
		assert.Equal(t, "/login", out.loc, target)
	}
}

func TestAuthMiddleware_ShouldAcceptRequest_When_SecondCsAuthCookieIsLive(t *testing.T) {
	t.Parallel()
	v := liveValidator{"t1": true}
	for name, values := range map[string][]string{
		"stale then live": {"stale", "t1"},
		"live then stale": {"t1", "stale"},
		"empty then live": {"", "t1"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
		for _, val := range values {
			req.AddCookie(&http.Cookie{Name: "cs_auth", Value: val})
		}
		out := runAuth(t, v, req)
		assert.True(t, out.reached, name)
		assert.Equal(t, CredentialCookie, out.kind, name)
	}
}

func TestAuthMiddleware_ShouldRedirectOnce_When_TwoUnknownCookies(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodGet, "/sessions/abc", nil)
	req.AddCookie(&http.Cookie{Name: "cs_auth", Value: "stale1"})
	req.AddCookie(&http.Cookie{Name: "cs_auth", Value: "stale2"})
	out := runAuth(t, liveValidator{"t1": true}, req)
	assert.False(t, out.reached)
	assert.Equal(t, http.StatusFound, out.code)
	assert.Equal(t, "/login?next=%2Fsessions%2Fabc", out.loc)

	// The login page is exempt, so following the redirect never bounces again.
	login := httptest.NewRequest(http.MethodGet, out.loc, nil)
	login.AddCookie(&http.Cookie{Name: "cs_auth", Value: "stale1"})
	login.AddCookie(&http.Cookie{Name: "cs_auth", Value: "stale2"})
	assert.True(t, runAuth(t, liveValidator{"t1": true}, login).reached)
}

func TestAuthMiddleware_ShouldTryOnlyFirst32DistinctCookies_When_ManySent(t *testing.T) {
	t.Parallel()
	v := liveValidator{"live": true}
	build := func(liveAt int) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
		for i := 0; i < 100; i++ {
			val := fmt.Sprintf("stale%d", i)
			if i == liveAt {
				val = "live"
			}
			req.AddCookie(&http.Cookie{Name: "cs_auth", Value: val})
		}
		return req
	}
	assert.True(t, runAuth(t, v, build(31)).reached, "32nd distinct value is tried")
	assert.False(t, runAuth(t, v, build(32)).reached, "values past the cap are ignored")
}

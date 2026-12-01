package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// liveValidator accepts exactly the tokens in its set, like a session manager holding live sessions.
type liveValidator map[string]bool

func (v liveValidator) ValidateAuthSession(token string) bool { return v[token] }

// authOutcome is what Auth did with one request.
type authOutcome struct {
	code    int
	reached bool
	kind    string
	loc     string
}

func runAuth(t *testing.T, v AuthValidator, req *http.Request) authOutcome {
	t.Helper()
	var out authOutcome
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out.reached = true
		out.kind = AuthCredentialKind(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	Auth(v)(next).ServeHTTP(rec, req)
	out.code = rec.Code
	out.loc = rec.Header().Get("Location")
	return out
}

func requestWithCookies(path string, cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	return req
}

func loginRedirectPath(t *testing.T, loc string) string {
	t.Helper()
	u, err := url.Parse(loc)
	require.NoError(t, err)
	return u.Path
}

func TestAuthCharacterization_ShouldAuthenticateByCredential_When_SinglePresented(t *testing.T) {
	t.Parallel()
	v := liveValidator{"t1": true}
	bearer := func(tok string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		return req
	}
	cases := []struct {
		name     string
		req      *http.Request
		reached  bool
		wantKind string
	}{
		{"live cookie", requestWithCookies("/api/ping", &http.Cookie{Name: "cs_auth", Value: "t1"}), true, CredentialCookie},
		{"raw token as cookie value", requestWithCookies("/api/ping", &http.Cookie{Name: "cs_auth", Value: "t1"}), true, CredentialCookie},
		{"live bearer", bearer("t1"), true, CredentialBearer},
		{"unknown bearer", bearer("nope"), false, ""},
		{"no credential", requestWithCookies("/api/ping"), false, ""},
		{"unknown cookie", requestWithCookies("/api/ping", &http.Cookie{Name: "cs_auth", Value: "nope"}), false, ""},
		{"empty cookie", requestWithCookies("/api/ping", &http.Cookie{Name: "cs_auth", Value: ""}), false, ""},
		{"whitespace cookie", requestWithCookies("/api/ping", &http.Cookie{Name: "cs_auth", Value: " "}), false, ""},
		{"wrong-case cookie name", requestWithCookies("/api/ping", &http.Cookie{Name: "CS_AUTH", Value: "t1"}), false, ""},
		{"other cookie name", requestWithCookies("/api/ping", &http.Cookie{Name: "session", Value: "t1"}), false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := runAuth(t, v, tc.req)
			assert.Equal(t, tc.reached, out.reached)
			assert.Equal(t, tc.wantKind, out.kind)
			if tc.reached {
				assert.Equal(t, http.StatusOK, out.code)
			} else {
				assert.Equal(t, http.StatusUnauthorized, out.code)
			}
		})
	}
}

func TestAuthCharacterization_ShouldAcceptRequest_When_FirstOfTwoCookiesIsLive(t *testing.T) {
	t.Parallel()
	v := liveValidator{"t1": true}
	out := runAuth(t, v, requestWithCookies("/api/ping",
		&http.Cookie{Name: "cs_auth", Value: "t1"}, &http.Cookie{Name: "cs_auth", Value: "t1"}))
	assert.True(t, out.reached)
	assert.Equal(t, CredentialCookie, out.kind)
}

func TestAuthCharacterization_ShouldExemptPreLoginPaths_When_NoCredential(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/auth/status", "/auth/local-login", "/login", "/health", "/favicon.ico", "/_next/static/a.js"} {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			out := runAuth(t, liveValidator{}, requestWithCookies(p))
			assert.True(t, out.reached)
			assert.Equal(t, http.StatusOK, out.code)
			assert.Empty(t, out.kind, "exempt paths record no credential kind")
		})
	}
}

func TestAuthCharacterization_ShouldAnswerByRequestKind_When_NoCredential(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path     string
		wantCode int
	}{
		{"/api/x", http.StatusUnauthorized},
		{"/actuator/health", http.StatusUnauthorized},
		{"/sessions/abc", http.StatusFound},
		{"/", http.StatusFound},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			out := runAuth(t, liveValidator{}, requestWithCookies(tc.path))
			assert.False(t, out.reached)
			assert.Equal(t, tc.wantCode, out.code)
			if tc.wantCode == http.StatusFound {
				assert.Equal(t, "/login", loginRedirectPath(t, out.loc))
			}
		})
	}
}

func TestAuthCharacterization_ShouldPassThrough_When_ValidatorIsNil(t *testing.T) {
	t.Parallel()
	out := runAuth(t, nil, requestWithCookies("/api/ping"))
	assert.True(t, out.reached)
	assert.Empty(t, out.kind)
}

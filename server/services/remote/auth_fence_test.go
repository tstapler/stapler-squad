package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
)

const (
	fenceToken  = "valid-token"
	fencePath   = "/api/session.v1.SessionService/CreateRemote"
	fenceExempt = "/health"
)

type stubValidator struct{}

func (stubValidator) ValidateAuthSession(token string) bool { return token == fenceToken }

// fenceOutcome drives requireAuthenticatedCaller through middleware.Auth, the only way the verified
// credential reaches a context. reached is false when Auth itself answered (401) without calling the handler.
func fenceOutcome(t *testing.T, req *http.Request) (reached bool, err error) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		err = requireAuthenticatedCaller(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	middleware.Auth(stubValidator{})(handler).ServeHTTP(httptest.NewRecorder(), req)
	return reached, err
}

func TestRequireAuthenticatedCaller_should_Pass_When_ValidBearerOrCookie(t *testing.T) {
	t.Parallel()
	bearer := httptest.NewRequest(http.MethodPost, fencePath, nil)
	bearer.Header.Set("Authorization", "Bearer "+fenceToken)
	cookie := httptest.NewRequest(http.MethodPost, fencePath, nil)
	cookie.AddCookie(&http.Cookie{Name: "cs_auth", Value: fenceToken})

	for name, req := range map[string]*http.Request{"bearer": bearer, "cookie": cookie} {
		reached, err := fenceOutcome(t, req)
		require.True(t, reached, name)
		require.NoError(t, err, name)
	}
}

func TestRequireAuthenticatedCaller_should_ReturnUnauthenticated_When_NoCredentialOrNoIdentityInContext(t *testing.T) {
	t.Parallel()
	// acknowledge_trust is a UX confirmation and is never an input to the fence; the field arrives with
	// Story 3.1.1, so this loop only proves the outcome does not vary with a caller-claimed acknowledgement.
	for _, acknowledgeTrust := range []bool{false, true} {
		// No identity in the context at all (auth disabled, or a path that bypassed Auth).
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(requireAuthenticatedCaller(context.Background())), "ack=%v", acknowledgeTrust)

		// An exempt path reaches the handler through Auth without any credential recorded.
		reached, err := fenceOutcome(t, httptest.NewRequest(http.MethodPost, fenceExempt, nil))
		require.True(t, reached)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "ack=%v", acknowledgeTrust)

		// A wrong token never reaches the handler: Auth answers 401 first.
		bad := httptest.NewRequest(http.MethodPost, fencePath, nil)
		bad.Header.Set("Authorization", "Bearer wrong")
		reached, err = fenceOutcome(t, bad)
		require.False(t, reached)
		require.NoError(t, err)

		// No credential at all is refused by Auth the same way.
		reached, _ = fenceOutcome(t, httptest.NewRequest(http.MethodPost, fencePath, nil))
		require.False(t, reached)
	}
}

// Accepted residual (ADR-002 item 6): every agent session's MCP config holds the local API token as a
// bearer header (session/launch/mcp.go), so a prompt-injected agent passes the fence. That is accepted
// because such an agent can already edit config.json. The fence stops callers with no credential at all,
// not an agent that holds the token.
func TestAuthFence_should_AcceptBearerToken_When_CallerHoldsLocalToken_AcceptedResidual(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodPost, fencePath, nil)
	req.Header.Set("Authorization", "Bearer "+fenceToken)
	reached, err := fenceOutcome(t, req)
	require.True(t, reached)
	require.NoError(t, err)
}

func TestUpdateRemote_should_ReturnUnauthenticated_When_SavedRemoteIsCommandAndRequestOmitsKind(t *testing.T) {
	t.Parallel()
	saved := savedOfKind("command")
	cfg := &config.Config{Remotes: []config.RemoteConfig{saved}}
	svc := newKindsService(t, cfg, true)
	// The request omits kind (empty means ssh) and edits only the base path.
	req := &sessionv1.UpdateRemoteRequest{Name: saved.Name, BasePath: "/elsewhere"}

	_, err := svc.UpdateRemote(anonymousCtx(t), connect.NewRequest(req))

	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Equal(t, saved, cfg.Remotes[0], "no silent base-path edit")
}

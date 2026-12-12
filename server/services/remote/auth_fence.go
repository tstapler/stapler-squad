package remote

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/server/middleware"
)

// requireAuthenticatedCaller admits a request only when middleware.Auth recorded a verified credential (the
// local API token as a bearer header, or a signed-in session cookie). It fails closed: a context with no
// recorded credential, including auth being disabled, is refused, whatever require_local_auth says.
//
// Accepted residual (ADR-002 item 6): an agent session holds the local token and passes, because it can
// already edit config.json. The fence stops callers with no credential. acknowledge_trust is UX only and
// is never an input here.
func requireAuthenticatedCaller(ctx context.Context) error {
	if cred := middleware.AuthCredentialKind(ctx); cred == middleware.CredentialBearer || cred == middleware.CredentialCookie {
		return nil
	}
	return connect.NewError(connect.CodeUnauthenticated,
		errors.New("this remote kind needs an authenticated caller: sign in or present the API token"))
}

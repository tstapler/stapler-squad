package middleware

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
)

// Owner-only actions (waiving a criterion, deciding a plan) need a signed-in browser on every
// listener, loopback included and whatever require_local_auth says: neither the absence of an
// agent header nor a bearer token identifies the owner.

const (
	// OwnerSignInHeader is set on the refusal so the web UI can offer sign-in and retry.
	OwnerSignInHeader = "X-Stapler-Owner-Sign-In"
	ownerSignInValue  = "required"
	ownerSessionName  = "cs_auth" // must equal server/auth.AuthCookieName
)

type ownerSessionKey struct{}

// WithOwnerSession records on each request whether its cs_auth cookie is a live sign-in session.
// valid must reject the local API token: pass SessionManager.ValidateAuthSession, never LocalValidator.
func WithOwnerSession(valid func(token string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if HasOwnerSession(r, valid) {
				r = r.WithContext(ContextWithOwnerSession(r.Context()))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HasOwnerSession reports whether r carries a cs_auth cookie that valid accepts.
func HasOwnerSession(r *http.Request, valid func(token string) bool) bool {
	if valid == nil {
		return false
	}
	tried := map[string]bool{}
	for _, cookie := range r.Cookies() {
		if cookie.Name != ownerSessionName || cookie.Value == "" || tried[cookie.Value] {
			continue
		}
		tried[cookie.Value] = true
		if valid(cookie.Value) {
			return true
		}
		if len(tried) == maxCookieLookups {
			break
		}
	}
	return false
}

// ContextWithOwnerSession marks ctx as coming from the signed-in owner. Production code
// reaches it through WithOwnerSession, and through GuidanceRequestService.FinishPendingAskEffects,
// which replays a decision SubmitAsk recorded from a signed-in owner. Tests call it directly.
func ContextWithOwnerSession(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownerSessionKey{}, true)
}

// RequireOwner returns nil for a signed-in owner and a PermissionDenied refusal otherwise.
// It fails closed: a context nothing stamped is refused.
func RequireOwner(ctx context.Context) error {
	if signedIn, _ := ctx.Value(ownerSessionKey{}).(bool); signedIn {
		return nil
	}
	err := connect.NewError(connect.CodePermissionDenied,
		errors.New("sign in to stapler-squad in this browser to do this: it is reserved for the owner"))
	err.Meta().Set(OwnerSignInHeader, ownerSignInValue)
	return err
}

// IsOwnerSignInRequired reports whether err is RequireOwner's refusal.
func IsOwnerSignInRequired(err error) bool {
	var connectErr *connect.Error
	return errors.As(err, &connectErr) && connectErr.Meta().Get(OwnerSignInHeader) == ownerSignInValue
}

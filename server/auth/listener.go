package auth

import "net/http"

// Listener names the server listener a request arrived on.
const (
	ListenerLocal   = "local"
	ListenerRemote  = "remote"
	ListenerUnknown = "unknown"
)

// ListenerResolver reports which listener served a request: ListenerLocal,
// ListenerRemote or ListenerUnknown. The server package supplies the real one
// because server/auth cannot import the listener stamp's package.
//
// It is injected via WithListener/WithLoginListener and drives the cookie policy.
type ListenerResolver func(*http.Request) string

// DefaultListenerResolver is used when no resolver is injected; it never guesses.
func DefaultListenerResolver(*http.Request) string { return ListenerUnknown }

// WithListener injects a ListenerResolver into RegisterRoutes.
func WithListener(r ListenerResolver) RouteOption {
	return func(h *httpHandlers) { h.listener = r }
}

// LocalLoginOption customizes NewLocalLogin.
type LocalLoginOption func(*LocalLogin)

// WithLoginListener injects a ListenerResolver into LocalLogin. It is the
// LocalLogin counterpart of WithListener (Go cannot overload one name over two option types).
func WithLoginListener(r ListenerResolver) LocalLoginOption {
	return func(l *LocalLogin) { l.listener = r }
}

// WithTrustedProxyHost injects the trusted-proxy-host predicate that decides
// whether X-Forwarded-Proto: https can make a session cookie Secure.
func WithTrustedProxyHost(isTrusted func(string) bool) RouteOption {
	return func(h *httpHandlers) { h.isTrustedProxyHost = isTrusted }
}

// WithLoginTrustedProxyHost is the LocalLogin counterpart of WithTrustedProxyHost.
func WithLoginTrustedProxyHost(isTrusted func(string) bool) LocalLoginOption {
	return func(l *LocalLogin) { l.isTrustedProxyHost = isTrusted }
}

// WithLoginAllowedOrigin injects the server's allowed-origin predicate (the set
// HostGuard uses) for LocalLogin's logout Origin check. Without it, any
// request that carries an Origin header is refused.
func WithLoginAllowedOrigin(isAllowed func(string) bool) LocalLoginOption {
	return func(l *LocalLogin) { l.isAllowedOrigin = isAllowed }
}

// WithLoginSessionRPID makes LocalLogin confine each session it mints to the
// proxy origin rpIDOf names for the request ("" keeps it LAN class).
func WithLoginSessionRPID(rpIDOf func(*http.Request) string) LocalLoginOption {
	return func(l *LocalLogin) { l.sessionRPID = rpIDOf }
}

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
// The resolver is injected via WithListener/WithLoginListener but has no
// consumers yet; they arrive in A2 (Story 1.1.4).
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

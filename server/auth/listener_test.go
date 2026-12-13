package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListenerResolver_ShouldReturnUnknown_WhenNoStamp(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	if got := DefaultListenerResolver(req); got != ListenerUnknown {
		t.Fatalf("default resolver = %q, want %q", got, ListenerUnknown)
	}
}

func TestWithListener_ShouldInjectResolverIntoBothHandlerSets_WhenOptionApplied(t *testing.T) {
	t.Parallel()
	custom := func(*http.Request) string { return ListenerRemote }
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	h := &httpHandlers{}
	WithListener(custom)(h)
	l := NewLocalLogin(NewSessionManager(""), nil, WithLoginListener(custom))

	if h.listener(req) != ListenerRemote || l.listener(req) != ListenerRemote {
		t.Fatal("injected resolver was not used")
	}
	if got := NewLocalLogin(NewSessionManager(""), nil).listener(req); got != ListenerUnknown {
		t.Fatalf("default LocalLogin resolver = %q, want unknown", got)
	}
}

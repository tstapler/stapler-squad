package auth

import (
	"context"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/tstapler/stapler-squad/log"
)

// Bounded label values: nothing a client sends ever reaches a label.
const (
	loginResultOK   = "ok"
	loginResultFail = "fail"
	methodUnknown   = "unknown"
)

// authMetrics counts sign-in health. A nil *authMetrics is a no-op, so call sites never branch.
type authMetrics struct {
	login   metric.Int64Counter
	logout  metric.Int64Counter
	expired metric.Int64Counter
}

// newAuthMetrics registers the counters on meter. Instruments from a no-op or failing meter are
// left nil-safe: a registration error disables that counter, never auth.
func newAuthMetrics(meter metric.Meter) *authMetrics {
	m := &authMetrics{}
	var err error
	if m.login, err = meter.Int64Counter("auth_login_total", metric.WithDescription("Sign-ins by method and result")); err != nil {
		log.Warn("auth metrics: register auth_login_total", "err", err)
	}
	if m.logout, err = meter.Int64Counter("auth_logout_total", metric.WithDescription("Sign-outs by listener")); err != nil {
		log.Warn("auth metrics: register auth_logout_total", "err", err)
	}
	if m.expired, err = meter.Int64Counter("auth_session_expired_total", metric.WithDescription("Sessions removed after expiry, by method")); err != nil {
		log.Warn("auth metrics: register auth_session_expired_total", "err", err)
	}
	return m
}

func add(c metric.Int64Counter, attrs ...attribute.KeyValue) {
	if c != nil {
		c.Add(context.Background(), 1, metric.WithAttributes(attrs...))
	}
}

func (m *authMetrics) recordLogin(method SessionMethod, ok bool) {
	if m == nil {
		return
	}
	result := loginResultFail
	if ok {
		result = loginResultOK
	}
	add(m.login, attribute.String("method", methodLabel(method)), attribute.String("result", result))
}

func (m *authMetrics) recordLogout(listener string) {
	if m == nil {
		return
	}
	add(m.logout, attribute.String("listener", listenerLabel(listener)))
}

func (m *authMetrics) recordExpired(method SessionMethod) {
	if m == nil {
		return
	}
	add(m.expired, attribute.String("method", methodLabel(method)))
}

// methodLabel maps a stored method onto the closed label set.
func methodLabel(m SessionMethod) string {
	switch m {
	case SessionMethodLocalCode, SessionMethodPasskey:
		return string(m)
	}
	return methodUnknown
}

// listenerLabel maps whatever a resolver returned onto the closed label set.
func listenerLabel(l string) string {
	switch l {
	case ListenerLocal, ListenerRemote:
		return l
	}
	return ListenerUnknown
}

// recordLogoutAudit counts and logs one sign-out. method is the first live presented session's
// method (read before revocation), "unknown" when none is live. Logs carry no token values.
func recordLogoutAudit(r *http.Request, sm *SessionManager, listener ListenerResolver, m *authMetrics) {
	l := ListenerUnknown
	if listener != nil {
		l = listenerLabel(listener(r))
	}
	method := methodUnknown
	for _, t := range presentedSessionTokens(r) {
		if info, ok := sm.SessionInfo(t); ok {
			method = methodLabel(info.Method)
			break
		}
	}
	m.recordLogout(l)
	log.Info("auth_logout", "listener", l, "method", method)
}

// WithMetrics makes the SessionManager count expiry removals on meter.
func WithMetrics(meter metric.Meter) SessionManagerOption {
	return func(sm *SessionManager) { sm.metrics = newAuthMetrics(meter) }
}

// WithLoginMetrics makes LocalLogin count exchanges and logouts on meter.
func WithLoginMetrics(meter metric.Meter) LocalLoginOption {
	return func(l *LocalLogin) { l.metrics = newAuthMetrics(meter) }
}

// WithRouteMetrics makes RegisterRoutes' passkey login and logout handlers count on meter.
func WithRouteMetrics(meter metric.Meter) RouteOption {
	return func(h *httpHandlers) { h.metrics = newAuthMetrics(meter) }
}

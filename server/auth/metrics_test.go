package auth

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/tstapler/stapler-squad/log"
)

func newManualMeter() (*sdkmetric.ManualReader, *sdkmetric.MeterProvider) {
	reader := sdkmetric.NewManualReader()
	return reader, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
}

// collect returns "k=v,k=v" label sets to counter values for one metric name, plus every label value seen.
func collect(t *testing.T, reader *sdkmetric.ManualReader, name string) (map[string]int64, []string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	points := map[string]int64{}
	var values []string
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok)
			for _, dp := range sum.DataPoints {
				var parts []string
				for _, kv := range dp.Attributes.ToSlice() {
					parts = append(parts, string(kv.Key)+"="+kv.Value.AsString())
					values = append(values, kv.Value.AsString())
				}
				sort.Strings(parts)
				points[strings.Join(parts, ",")] += dp.Value
			}
		}
	}
	return points, values
}

func exchangeCode(l *LocalLogin, code string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+code, nil)
	w := httptest.NewRecorder()
	l.exchange(w, r)
	return w
}

func TestAuthMetrics_ShouldCountOkAndFailLogin_When_ValidAndInvalidCodeExchanged(t *testing.T) {
	t.Parallel()
	reader, mp := newManualMeter()
	l, _ := newLoginHarness(t, WithLoginMetrics(mp.Meter("test")))
	l.codes["good"] = l.now().Add(time.Minute)

	require.Equal(t, http.StatusFound, exchangeCode(l, "good").Code)
	require.Equal(t, http.StatusFound, exchangeCode(l, "bad").Code)

	points, _ := collect(t, reader, "auth_login_total")
	assert.Equal(t, int64(1), points["method=local_code,result=ok"])
	assert.Equal(t, int64(1), points["method=local_code,result=fail"])
}

func TestAuthMetrics_ShouldCountLogoutWithListenerLabel_When_LogoutServed(t *testing.T) {
	t.Parallel()
	reader, mp := newManualMeter()
	stamped := ""
	l, sessions := newLoginHarness(t,
		WithLoginMetrics(mp.Meter("test")),
		WithLoginAllowedOrigin(func(string) bool { return true }),
		WithLoginListener(func(*http.Request) string { return stamped }),
	)
	mux := http.NewServeMux()
	RegisterLocalLoginRoutes(mux, l, true)
	tok, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, postLogout(mux, "localhost:8543", "", tok).Code)
	points, _ := collect(t, reader, "auth_logout_total")
	assert.Equal(t, map[string]int64{"listener=unknown": 1}, points, "an unstamped request is unknown")
}

func TestAuthMetrics_ShouldCountExpiryOnceAtRemoval_When_ValidatedTwiceAfterExpiry(t *testing.T) {
	t.Parallel()
	reader, mp := newManualMeter()
	clock := &fakeClock{t: statusEpoch}
	sm := NewSessionManager("", WithClock(clock.Now), WithMetrics(mp.Meter("test")))
	t.Cleanup(sm.Close)
	tok, err := sm.CreateAuthSessionTTL(12*time.Hour, SessionMethodLocalCode)
	require.NoError(t, err)

	clock.Advance(12*time.Hour + time.Minute)
	assert.False(t, sm.ValidateAuthSession(tok))
	assert.False(t, sm.ValidateAuthSession(tok))

	points, _ := collect(t, reader, "auth_session_expired_total")
	assert.Equal(t, map[string]int64{"method=local_code": 1}, points)
}

func TestAuthMetrics_ShouldCountExpiry_When_BackgroundSweepRemovesSession(t *testing.T) {
	t.Parallel()
	reader, mp := newManualMeter()
	clock := &fakeClock{t: statusEpoch}
	sm := NewSessionManager("", WithClock(clock.Now), WithMetrics(mp.Meter("test")))
	t.Cleanup(sm.Close)
	_, err := sm.CreateAuthSessionTTL(time.Hour, SessionMethodPasskey)
	require.NoError(t, err)

	clock.Advance(2 * time.Hour)
	sm.removeExpired()
	sm.removeExpired()

	points, _ := collect(t, reader, "auth_session_expired_total")
	assert.Equal(t, map[string]int64{"method=passkey": 1}, points)
}

func TestAuthMetrics_ShouldKeepLabelsBounded_When_AnyPointRecorded(t *testing.T) {
	t.Parallel()
	reader, mp := newManualMeter()
	secretListener := "evil-listener-c0de-secret"
	l, sessions := newLoginHarness(t,
		WithLoginMetrics(mp.Meter("test")),
		WithLoginAllowedOrigin(func(string) bool { return true }),
		WithLoginListener(func(*http.Request) string { return secretListener }),
	)
	mux := http.NewServeMux()
	RegisterLocalLoginRoutes(mux, l, true)
	l.codes["good"] = l.now().Add(time.Minute)
	exchangeCode(l, "good")
	exchangeCode(l, "bad-code-secret")
	tok, err := sessions.CreateAuthSession(SessionMethodLocalCode)
	require.NoError(t, err)
	postLogout(mux, "localhost:8543", "", tok)

	allowed := map[string]bool{"ok": true, "fail": true, "local_code": true, "passkey": true, "token": true, "unknown": true, "local": true, "remote": true}
	for _, name := range []string{"auth_login_total", "auth_logout_total"} {
		points, values := collect(t, reader, name)
		require.NotEmpty(t, points, name)
		for _, v := range values {
			assert.True(t, allowed[v], "%s label value %q is outside the bounded set", name, v)
		}
	}
	points, _ := collect(t, reader, "auth_logout_total")
	assert.Equal(t, map[string]int64{"listener=unknown": 1}, points, "a resolver answer outside the enum is recorded as unknown")
}

// Not parallel: newTestHandler isolates state through t.Setenv.
func TestAuthMetrics_ShouldCountFailedPasskeyLogin_When_FinishLoginRejected(t *testing.T) {
	reader, mp := newManualMeter()
	wa := newTestHandler(t, []string{"localhost"}, nil)
	h := newStatusHandlers(NewSessionManager(""), wa, false, true, "")
	h.metrics = newAuthMetrics(mp.Meter("test"))

	r := httptest.NewRequest(http.MethodPost, "/auth/login/finish?ceremony_key=nope", nil)
	w := httptest.NewRecorder()
	h.finishLogin(w, r)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	points, _ := collect(t, reader, "auth_login_total")
	assert.Equal(t, map[string]int64{"method=passkey,result=fail": 1}, points)
}

// syncBuffer lets the slog handler write while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Not parallel: it swaps the process-wide default slog logger.
func TestAuthLogs_ShouldNeverContainCodeCookieOrToken_When_ExchangeLogoutExpiryRun(t *testing.T) {
	var buf syncBuffer
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })

	clock := &fakeClock{t: statusEpoch}
	sessions := NewSessionManager("", WithClock(clock.Now))
	t.Cleanup(sessions.Close)
	const localToken = "the-local-api-token-secret"
	l := NewLocalLogin(sessions, NewLocalValidator(sessions, localToken),
		WithLoginAllowedOrigin(func(string) bool { return true }))
	mux := http.NewServeMux()
	RegisterLocalLoginRoutes(mux, l, true)

	minted := mint(l, localToken)
	require.Equal(t, http.StatusOK, minted.Code)
	code := strings.Split(strings.Split(minted.Body.String(), `"code":"`)[1], `"`)[0]
	ex := exchangeCode(l, code)
	require.Equal(t, http.StatusFound, ex.Code)
	cookies := ex.Result().Cookies()
	require.Len(t, cookies, 1)
	session := cookies[0].Value
	exchangeCode(l, "burned-code-secret")
	require.Equal(t, http.StatusOK, postLogout(mux, "localhost:8543", "", session).Code)
	stale, err := sessions.CreateAuthSessionTTL(time.Minute, SessionMethodLocalCode)
	require.NoError(t, err)
	clock.Advance(time.Hour)
	assert.False(t, sessions.ValidateAuthSession(stale))

	out := buf.String()
	for _, name := range []string{"auth_code_mint", "auth_code_exchange", "auth_logout", "auth_session_expired"} {
		assert.Contains(t, out, name, "expected log line")
	}
	for _, secret := range []string{code, session, stale, localToken, "burned-code-secret", "cs_auth"} {
		assert.NotContains(t, out, secret, "logs must never contain a code, cookie or token")
	}
}

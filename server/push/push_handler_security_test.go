package push

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func postSubscribe(h *PushHandler, contentType, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func subscriptionJSON(endpoint string) string {
	return `{"endpoint":"` + endpoint + `","keys":{"p256dh":"k","auth":"a"}}`
}

func TestSubscribeRoute_should_Refuse_When_TheSubscriptionIsNotFromAPushService(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	h := NewPushHandler(ps)
	for name, c := range map[string]struct{ contentType, body string }{
		"plain http":      {"application/json", subscriptionJSON("http://fcm.googleapis.com/fcm/send/x")},
		"loopback":        {"application/json", subscriptionJSON("https://127.0.0.1:9/x")},
		"private address": {"application/json", subscriptionJSON("https://192.168.1.4/x")},
		"unknown host":    {"application/json", subscriptionJSON("https://collector.example.com/x")},
		"look-alike host": {"application/json", subscriptionJSON("https://fcm.googleapis.com.example.com/x")},
		"userinfo":        {"application/json", subscriptionJSON("https://u:p@fcm.googleapis.com/x")},
		"other port":      {"application/json", subscriptionJSON("https://fcm.googleapis.com:8443/x")},
		"missing keys":    {"application/json", `{"endpoint":"https://fcm.googleapis.com/x"}`},
		"not json type":   {"text/plain", subscriptionJSON("https://fcm.googleapis.com/x")},
		"oversized":       {"application/json", subscriptionJSON("https://fcm.googleapis.com/" + strings.Repeat("a", 9000))},
	} {
		rec := postSubscribe(h, c.contentType, c.body)
		assert.GreaterOrEqual(t, rec.Code, 400, name)
	}
	assert.Empty(t, ps.GetSubscriptions())
}

func TestSubscribeRoute_should_Accept_When_TheEndpointIsAKnownPushService(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	h := NewPushHandler(ps)
	for _, endpoint := range []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://web.push.apple.com/QOk",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
	} {
		assert.Equal(t, http.StatusOK, postSubscribe(h, "application/json; charset=utf-8", subscriptionJSON(endpoint)).Code, endpoint)
	}
	assert.Len(t, ps.GetSubscriptions(), 4)
}

func flagOn() bool { return true }

func TestSubscribeRoute_should_BehaveAsBefore_When_TheChecksAreOff(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(func() bool { return false })
	mux := http.NewServeMux()
	NewPushHandler(ps).RegisterRoutes(mux)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/push/subscribe",
		strings.NewReader(`{"endpoint":"http://127.0.0.1:9/any"}`)))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, ps.recipients(), 1)
}

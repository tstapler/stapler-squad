package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTelemetryRedact_ShouldKeepCodeOutOfEverySpanAttribute_When_ExchangeServedThroughRealOtelhttp(t *testing.T) {
	t.Parallel()
	const secret = "c0de-SECRET-9f3a"
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

	exchange := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/", http.StatusFound)
	})
	srv, _ := newChainTestServer(t, "localhost:8543")
	srv.Mux().Handle("/auth/local-login", exchange)
	handler := instrumentHTTP(wrapOuterMiddleware(srv.localChain(), srv.origins), "stapler-squad-http",
		otelhttp.WithTracerProvider(provider))

	req := httptest.NewRequest(http.MethodGet, "/auth/local-login?code="+secret+"&next=%2Fsessions%2Fabc", nil)
	req.Host = "localhost:8543"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusFound, rec.Code)

	spans := recorder.Ended()
	require.NotEmpty(t, spans)
	for _, span := range spans {
		var dump strings.Builder
		fmt.Fprintf(&dump, "%s|", span.Name())
		for _, a := range span.Attributes() {
			fmt.Fprintf(&dump, "%s=%s|", a.Key, a.Value.String())
		}
		for _, e := range span.Events() {
			fmt.Fprintf(&dump, "%s|", e.Name)
			for _, a := range e.Attributes {
				fmt.Fprintf(&dump, "%s=%s|", a.Key, a.Value.String())
			}
		}
		assert.Contains(t, dump.String(), "url.path=/auth/local-login", "the recorded attributes must include the path, so the scan sees real data")
		assert.NotContains(t, dump.String(), secret, "span %q leaks the sign-in code", span.Name())
		assert.NotContains(t, dump.String(), "url.query", "span %q records the query", span.Name())
	}
}

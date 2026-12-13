package server

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// instrumentHTTP is the single choke point where both listeners get their otelhttp span, so a
// redaction option has one place to go if it is ever needed. Today none is: otelhttp v0.70.0
// records url.path but no query (go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp@v0.70.0/
// internal/semconv/server.go, RequestTraceAttrs), and the redaction test pins that.
func instrumentHTTP(h http.Handler, operation string, opts ...otelhttp.Option) http.Handler {
	opts = append([]otelhttp.Option{otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents)}, opts...)
	return otelhttp.NewHandler(h, operation, opts...)
}

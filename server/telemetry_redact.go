package server

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// instrumentHTTP wraps h in the server's otelhttp span. otelhttp v0.70 records the request path
// but never the query, so a sign-in "?code=" stays out of span attributes; the telemetry redaction
// test pins that against an upgrade that starts recording url.query.
func instrumentHTTP(h http.Handler, operation string, opts ...otelhttp.Option) http.Handler {
	opts = append([]otelhttp.Option{otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents)}, opts...)
	return otelhttp.NewHandler(h, operation, opts...)
}

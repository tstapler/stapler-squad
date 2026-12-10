package telemetry

import (
	"errors"
	"net"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/tstapler/stapler-squad/log"
)

// exportErrorLogWindow is the minimum gap between two logged OTLP export errors of the same class.
const exportErrorLogWindow = 60 * time.Second

// exportErrorHandler is the global OTel error handler: it drops or rate-limits OTLP export errors, passes others through.
type exportErrorHandler struct {
	silent bool // no telemetry env var set: drop export errors; otherwise log once per window per class
	window time.Duration
	now    func() time.Time
	warn   func(msg string, args ...any)

	mu      sync.Mutex
	classes map[string]*classState
}

// classState rate-limits one error class independently, so a new failure mode is never hidden by another's window.
type classState struct {
	lastLogged time.Time
	suppressed int
}

func newExportErrorHandler() *exportErrorHandler {
	return &exportErrorHandler{
		silent:  telemetryUnrequested(),
		window:  exportErrorLogWindow,
		now:     time.Now,
		warn:    log.Warn,
		classes: map[string]*classState{},
	}
}

// telemetryUnrequested reports whether no env var asks for OTLP export.
func telemetryUnrequested() bool {
	return os.Getenv("OTEL_ENABLED") != "true" &&
		os.Getenv("DD_TRACE_ENABLED") != "true" &&
		os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_HTTP_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") == "" &&
		!exporterRequested("OTEL_TRACES_EXPORTER") &&
		!exporterRequested("OTEL_METRICS_EXPORTER") &&
		!exporterRequested("OTEL_LOGS_EXPORTER")
}

// exporterRequested reports whether an OTEL_*_EXPORTER variable selects something other than "none".
func exporterRequested(key string) bool {
	v := strings.TrimSpace(os.Getenv(key))
	return v != "" && v != "none"
}

// exportErrorPrefixes are the exporters' own error prefixes: otlptrace "traces export: ...",
// otlpmetricgrpc v1.44 "failed to upload metrics: ..." and "failed to upload incomplete metrics (...)".
var exportErrorPrefixes = []string{
	"traces export", "metrics export", "logs export",
	"failed to upload metrics", "failed to upload incomplete metrics", "failed to upload logs",
}

// isExportError matches exporter-prefixed errors and transport-level network or gRPC unavailability errors.
func isExportError(err error) bool {
	msg := err.Error()
	for _, p := range exportErrorPrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	// Only dial/DNS failures: net.Error also matches context.DeadlineExceeded and any *url.Error, which would swallow ForceFlush/shutdown timeouts.
	var opErr *net.OpError
	var dnsErr *net.DNSError
	if errors.As(err, &opErr) || errors.As(err, &dnsErr) {
		return true
	}
	// gRPC status errors render as "rpc error: code = Unavailable desc = ..."; text match avoids a direct grpc dependency.
	return strings.Contains(msg, "rpc error: code = Unavailable") || strings.Contains(msg, "rpc error: code = DeadlineExceeded")
}

// httpAuthStatus matches a standalone 401/403, not digits inside a port or IP such as 127.0.0.1:40123.
var httpAuthStatus = regexp.MustCompile(`(^|[^\d.:])(401|403)([^\d.:]|$)`)

// errorClass buckets an export error so distinct failure modes (auth vs unreachable) are limited separately.
func errorClass(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case httpAuthStatus.MatchString(msg) ||
		strings.Contains(msg, "unauthorized") || strings.Contains(msg, "forbidden") ||
		strings.Contains(msg, "unauthenticated") || strings.Contains(msg, "permissiondenied"):
		return "auth"
	case strings.Contains(msg, "x509") || strings.Contains(msg, "tls:") || strings.Contains(msg, "certificate"):
		return "tls" // checked before "unreachable": gRPC reports TLS failures as Unavailable too
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "deadlineexceeded") || strings.Contains(msg, "deadline exceeded"):
		return "unreachable"
	default:
		return "other"
	}
}

// Handle implements otel.ErrorHandler.
func (h *exportErrorHandler) Handle(err error) {
	if err == nil {
		return
	}
	if !isExportError(err) {
		h.warn("opentelemetry error", "error", err)
		return
	}
	if h.silent {
		return
	}

	class := errorClass(err)
	h.mu.Lock()
	t := h.now()
	st := h.classes[class]
	if st == nil {
		st = &classState{}
		h.classes[class] = st
	}
	if !st.lastLogged.IsZero() && t.Sub(st.lastLogged) < h.window {
		st.suppressed++
		h.mu.Unlock()
		return
	}
	dropped := st.suppressed
	st.lastLogged = t
	st.suppressed = 0
	h.mu.Unlock()

	h.warn("opentelemetry export failed (further failures suppressed)",
		"error", err, "class", class, "suppress_window", h.window.String(), "suppressed_since_last_log", dropped)
}

// init installs the handler before the first batch export, which fires on a timer after package init.
func init() {
	otel.SetErrorHandler(newExportErrorHandler())
}

package telemetry

import (
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/tstapler/stapler-squad/log"
)

// exportErrorLogWindow is the minimum gap between two logged OTLP export errors.
const exportErrorLogWindow = 60 * time.Second

// exportErrorHandler is the global OTel error handler. The OTel SDK reports
// every failed OTLP export through it, which with no collector listening means
// one "connection refused" line per retry. Two modes:
//   - silent: no telemetry env var is set, so nobody asked for export; drop export errors.
//   - rate-limited: telemetry was requested; log one line per window with a drop count.
//
// Non-export errors always pass through to the log.
type exportErrorHandler struct {
	silent bool
	window time.Duration
	now    func() time.Time
	warn   func(msg string, args ...any)

	mu         sync.Mutex
	lastLogged time.Time
	suppressed int
}

func newExportErrorHandler() *exportErrorHandler {
	return &exportErrorHandler{
		silent: telemetryUnrequested(),
		window: exportErrorLogWindow,
		now:    time.Now,
		warn:   log.Warn,
	}
}

// telemetryUnrequested reports whether no env var asks for OTLP export.
func telemetryUnrequested() bool {
	return os.Getenv("OTEL_ENABLED") != "true" &&
		os.Getenv("DD_TRACE_ENABLED") != "true" &&
		os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == ""
}

// isExportError matches transport failures from the OTLP exporters
// ("traces export: ...", "metrics export: ...", "failed to ...", dial errors).
func isExportError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, " export: ") ||
		strings.HasPrefix(msg, "traces export") ||
		strings.HasPrefix(msg, "metrics export") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "dial tcp")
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

	h.mu.Lock()
	t := h.now()
	if !h.lastLogged.IsZero() && t.Sub(h.lastLogged) < h.window {
		h.suppressed++
		h.mu.Unlock()
		return
	}
	dropped := h.suppressed
	h.lastLogged = t
	h.suppressed = 0
	h.mu.Unlock()

	h.warn("opentelemetry export failed (further failures suppressed for 60s)",
		"error", err, "suppressed_since_last_log", dropped)
}

// Installed from init so it is in place before the first batch export fires
// (the batch processor exports on a timer, well after package init).
func init() {
	otel.SetErrorHandler(newExportErrorHandler())
}

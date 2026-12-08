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

// exportErrorHandler is the global OTel error handler: it drops or rate-limits OTLP export errors, passes others through.
type exportErrorHandler struct {
	silent bool // no telemetry env var set: drop export errors; otherwise log once per window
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
		os.Getenv("OTEL_EXPORTER_OTLP_HTTP_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") == "" &&
		os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") == ""
}

// isExportError matches the exporters' own "<signal> export: ..." error prefixes.
func isExportError(err error) bool {
	msg := err.Error()
	return strings.HasPrefix(msg, "traces export") ||
		strings.HasPrefix(msg, "metrics export") ||
		strings.HasPrefix(msg, "logs export")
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

	h.warn("opentelemetry export failed (further failures suppressed)",
		"error", err, "suppress_window", h.window.String(), "suppressed_since_last_log", dropped)
}

// init installs the handler before the first batch export, which fires on a timer after package init.
func init() {
	otel.SetErrorHandler(newExportErrorHandler())
}

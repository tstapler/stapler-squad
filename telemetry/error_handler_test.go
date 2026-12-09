package telemetry

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type logCapture struct{ calls []string }

func (c *logCapture) warn(msg string, _ ...any) { c.calls = append(c.calls, msg) }

func newTestHandler(silent bool, c *logCapture, clock *time.Time) *exportErrorHandler {
	return &exportErrorHandler{
		silent: silent,
		window: 60 * time.Second,
		now:    func() time.Time { return *clock },
		warn:   c.warn,
	}
}

var errRefused = errors.New(`traces export: Post "http://localhost:4318/v1/traces": dial tcp [::1]:4318: connect: connection refused`)

func TestExportErrorHandler_should_DropAllExportErrors_When_Silent(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	h := newTestHandler(true, c, &now)
	for i := 0; i < 10; i++ {
		h.Handle(errRefused)
		now = now.Add(time.Second)
	}
	require.Empty(t, c.calls)
}

func TestExportErrorHandler_should_LogOncePerWindow_When_RateLimited(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	h := newTestHandler(false, c, &now)
	for i := 0; i < 10; i++ {
		h.Handle(errRefused)
		now = now.Add(time.Second)
	}
	require.Len(t, c.calls, 1)
	require.Equal(t, 9, h.suppressed)
}

func TestExportErrorHandler_should_LogAgain_When_WindowExpires(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	h := newTestHandler(false, c, &now)
	h.Handle(errRefused)
	now = now.Add(61 * time.Second)
	h.Handle(errRefused)
	require.Len(t, c.calls, 2)
	require.Equal(t, 0, h.suppressed)
}

func TestExportErrorHandler_should_PassThrough_When_NotExportError(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	for _, silent := range []bool{true, false} {
		h := newTestHandler(silent, c, &now)
		h.Handle(errors.New("invalid span attribute"))
		h.Handle(errors.New("invalid span attribute"))
	}
	require.Len(t, c.calls, 4)
}

func TestTelemetryUnrequested(t *testing.T) { //nolint:paralleltest // mutates env
	for _, k := range []string{"OTEL_ENABLED", "DD_TRACE_ENABLED", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
		t.Setenv(k, "")
	}
	require.True(t, telemetryUnrequested())
	for _, k := range []string{"OTEL_ENABLED", "DD_TRACE_ENABLED"} {
		t.Setenv(k, "true")
		require.False(t, telemetryUnrequested(), k)
		t.Setenv(k, "")
	}
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_HTTP_ENDPOINT"} {
		t.Setenv(k, "http://localhost:4318")
		require.False(t, telemetryUnrequested(), k)
		t.Setenv(k, "")
	}
}

func TestExportErrorHandler_should_LogExactlyOnce_When_CalledConcurrently(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	logged := 0
	now := time.Unix(1000, 0)
	h := &exportErrorHandler{
		window: 60 * time.Second,
		now:    func() time.Time { return now },
		warn: func(string, ...any) {
			mu.Lock()
			logged++
			mu.Unlock()
		},
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Handle(errRefused)
		}()
	}
	wg.Wait()
	require.Equal(t, 1, logged)
	require.Equal(t, 49, h.suppressed)
}

func TestExportErrorHandler_should_IgnoreNil(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	newTestHandler(false, c, &now).Handle(nil)
	require.Empty(t, c.calls)
}

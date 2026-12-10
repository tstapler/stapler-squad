package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type logCapture struct{ calls []string }

func (c *logCapture) warn(msg string, _ ...any) { c.calls = append(c.calls, msg) }

func newTestHandler(silent bool, c *logCapture, clock *time.Time) *exportErrorHandler {
	return &exportErrorHandler{
		silent:  silent,
		window:  60 * time.Second,
		classes: map[string]*classState{},
		now:     func() time.Time { return *clock },
		warn:    c.warn,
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
	require.Equal(t, 9, h.classes["unreachable"].suppressed)
}

func TestExportErrorHandler_should_LogAgain_When_WindowExpires(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	h := newTestHandler(false, c, &now)
	h.Handle(errRefused)
	now = now.Add(61 * time.Second)
	h.Handle(errRefused)
	require.Len(t, c.calls, 2)
	require.Equal(t, 0, h.classes["unreachable"].suppressed)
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
		window:  60 * time.Second,
		classes: map[string]*classState{},
		now:     func() time.Time { return now },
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
	require.Equal(t, 49, h.classes["unreachable"].suppressed)
}

func TestExportErrorHandler_should_RateLimitMetricUploadErrors_When_RealExporterText(t *testing.T) {
	t.Parallel()
	// Verbatim shapes from otlpmetricgrpc v1.44.0 exporter.go:110-113.
	cause := errors.New("rpc error: code = Unavailable desc = connection error: desc = \"transport: Error while dialing: dial tcp [::1]:4317: connect: connection refused\"")
	for _, err := range []error{
		fmt.Errorf("failed to upload metrics: %w", cause),
		fmt.Errorf("failed to upload incomplete metrics (%w): %w", errors.New("partial"), cause),
		// Text-only form (no typed cause) so the prefix match alone must carry it.
		fmt.Errorf("failed to upload metrics: %w", errors.New("collector rejected the batch")),
	} {
		c, now := &logCapture{}, time.Unix(1000, 0)
		h := newTestHandler(false, c, &now)
		for i := 0; i < 5; i++ {
			h.Handle(err)
		}
		require.Len(t, c.calls, 1, err.Error())
		silent := newTestHandler(true, c, &now)
		silent.Handle(err)
		require.Len(t, c.calls, 1)
	}
}

func TestIsExportError_should_MatchTransportErrors_When_NoPrefix(t *testing.T) {
	t.Parallel()
	require.True(t, isExportError(errors.New("rpc error: code = Unavailable desc = x")))
	require.True(t, isExportError(&net.OpError{Op: "dial", Err: errors.New("refused")}))
	require.False(t, isExportError(errors.New("invalid span attribute")))
}

func TestIsExportError_should_NotSwallowTimeouts_When_NotDialFailure(t *testing.T) {
	t.Parallel()
	require.False(t, isExportError(context.DeadlineExceeded))
	require.False(t, isExportError(fmt.Errorf("flush: %w", context.DeadlineExceeded)))
	require.False(t, isExportError(&url.Error{Op: "Post", URL: "http://x", Err: errors.New("boom")}))
	require.True(t, isExportError(&net.DNSError{Err: "no such host", Name: "x"}))
}

func TestErrorClass(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, msg, want string }{
		{"http 401", "traces export: 401 Unauthorized", "auth"},
		{"http 403 status", "traces export: failed to send: status 403", "auth"},
		{"port containing 401 is not auth", "traces export: dial tcp 127.0.0.1:40123: connect: connection refused", "unreachable"},
		{"ip containing 403 is not auth", "traces export: dial tcp 10.0.403.7:4317: i/o timeout", "unreachable"},
		{"grpc unavailable", "failed to upload metrics: rpc error: code = Unavailable desc = connection refused", "unreachable"},
		{"x509 under unavailable is tls", `failed to upload metrics: rpc error: code = Unavailable desc = connection error: desc = "transport: authentication handshake failed: tls: failed to verify certificate: x509: certificate signed by unknown authority"`, "tls"},
		{"other", "traces export: collector rejected the batch", "other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, errorClass(errors.New(tt.msg)))
		})
	}
}

func TestExportErrorHandler_should_NotHideDifferentClass_When_WithinWindow(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	h := newTestHandler(false, c, &now)
	h.Handle(errRefused)
	h.Handle(errors.New(`traces export: failed to send to http://x/v1/traces: 401 Unauthorized`))
	h.Handle(errRefused)
	require.Len(t, c.calls, 2)
}

func TestTelemetryUnrequested_should_BeRequested_When_ExporterNotNone(t *testing.T) { //nolint:paralleltest // mutates env
	t.Setenv("OTEL_ENABLED", "")
	t.Setenv("DD_TRACE_ENABLED", "")
	t.Setenv("OTEL_TRACES_EXPORTER", "none")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	require.True(t, telemetryUnrequested())
	t.Setenv("OTEL_ENABLED", "false")
	t.Setenv("DD_TRACE_ENABLED", "false")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	require.True(t, telemetryUnrequested(), "false flags and an empty endpoint are not a request")
	t.Setenv("OTEL_METRICS_EXPORTER", "otlp")
	require.False(t, telemetryUnrequested())
}

func TestExportErrorHandler_should_IgnoreNil(t *testing.T) {
	t.Parallel()
	c, now := &logCapture{}, time.Unix(1000, 0)
	newTestHandler(false, c, &now).Handle(nil)
	require.Empty(t, c.calls)
}

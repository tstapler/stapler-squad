package server

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/telemetry"
)

// moveObserver returns the sessionmove.Service Observe hook: one session_move_phase_total
// increment (side, phase, result) and one info log line per phase change. Labels are bounded
// (two sides, a fixed phase set, ok/error); ids stay out of metrics.
func moveObserver() func(side, phase string, err error) {
	counter, cerr := telemetry.GetMeter().Int64Counter("session_move_phase_total",
		metric.WithDescription("Session move phase changes by side, phase and result"))
	return func(side, phase string, err error) {
		result := "ok"
		if err != nil {
			result = "error"
			log.Warn("session move phase change failed", "side", side, "phase", phase, "err", err)
		} else {
			log.Info("session move phase", "side", side, "phase", phase)
		}
		if cerr == nil {
			counter.Add(context.Background(), 1, metric.WithAttributes(
				attribute.String("side", side), attribute.String("phase", phase), attribute.String("result", result)))
		}
	}
}

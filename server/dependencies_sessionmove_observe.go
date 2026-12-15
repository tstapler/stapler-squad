package server

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/sessionmove"
	"github.com/tstapler/stapler-squad/telemetry"
)

// logMoveStepError is the sessionmove.Service OnStepError hook: one warn line per failed step with
// the move id, side, step and error, so a move that stopped is never silent.
func logMoveStepError(f sessionmove.StepFailure) {
	log.Warn("session move step failed", "move_id", string(f.MoveID), "side", f.Side, "step", f.Step, "err", f.Err)
}

// logMoveWarning is the sessionmove.Service OnWarning hook: a non-fatal degradation, such as a
// move that restarts from the summary, is one warn line.
func logMoveWarning(w sessionmove.MoveWarning) {
	log.Warn("session move degraded", "move_id", string(w.MoveID), "reason", w.Code, "detail", w.Detail)
}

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

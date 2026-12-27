package server

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

// moveInFlightSource is the slice of the move store the automation guard reads.
type moveInFlightSource interface {
	HasInFlightMove(ctx context.Context, sessionUUID string) (bool, error)
}

// moveHoldsSession tells automated start/revive/retry paths to leave a session alone while a move
// is quiescing or finalizing it. A store error answers true: a skipped tick retries, a restart
// mid-move aborts the move.
func moveHoldsSession(src moveInFlightSource) func(sessionUUID string) bool {
	return func(sessionUUID string) bool {
		if sessionUUID == "" {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		held, err := src.HasInFlightMove(ctx, sessionUUID)
		if err != nil {
			log.Warn("move guard: cannot read in-flight move, treating the session as held", "session", sessionUUID, "err", err)
			return true
		}
		return held
	}
}

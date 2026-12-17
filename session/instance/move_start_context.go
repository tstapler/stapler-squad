package instance

import (
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// MoveStartContext marks an instance that arrived through a session move. When its
// conversation cannot be resumed the start falls back to the handoff summary and says so,
// instead of the silent stale-UUID clear an ordinary session gets.
type MoveStartContext struct {
	MoveID string
	// HandoffSummary seeds the fresh conversation; empty means start without a seed.
	HandoffSummary string
	// OnFallback records the explicit fallback (ledger, banner flag, session_move_fallback_total).
	OnFallback func(reason movespec.FallbackReason)

	fallbackRecorded atomic.Bool
}

// SetMoveStartContext attaches (or with nil clears) the move context consulted by the stale-resume
// recovery. Construction-time wiring, like SetTaggingEngine: not actor-routed.
func (i *Instance) SetMoveStartContext(c *MoveStartContext) { i.moveStart.Store(c) }

// applyMoveFallback makes the stale-resume fallback explicit for a moved session: it reports
// resume_not_found once and seeds the restart from the handoff summary.
func (i *Instance) applyMoveFallback(c *MoveStartContext) {
	if c.fallbackRecorded.CompareAndSwap(false, true) && c.OnFallback != nil {
		c.OnFallback(movespec.FallbackResumeNotFound)
	}
	log.Warn("moved session could not resume its conversation; starting from the handoff summary",
		"session", i.Title, "move", c.MoveID, "reason", movespec.FallbackResumeNotFound, "seeded", c.HandoffSummary != "")
	if c.HandoffSummary == "" {
		return
	}
	i.mu().Lock()
	i.InitialPrompt = c.HandoffSummary
	i.mu().Unlock()
	// The record write takes the lock itself and republishes the snapshot, so it runs unlocked.
	record.StoreInitialPromptSentAt(&i.rec, time.Time{})
}

package steer

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/sessionports"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/prset"
)

// Deps are what the handlers need from BacklogService at construction. Every func is required.
type Deps struct {
	// Storage may be nil; the RPCs then answer Unavailable.
	Storage *session.Storage
	// ShutdownCtx stops verdict steering.
	ShutdownCtx context.Context
	// EventBus is read per call because the core installs it after construction; it may return nil.
	EventBus func() *events.EventBus

	// ScopeOn and RuleLProbe are the cleanup gate's reader:backlog switch and live-work probe.
	ScopeOn    func() bool
	RuleLProbe func() prset.LiveWorkProbe

	AutoReopenAfterFailedReview         func(ctx context.Context, itemID string) error
	ResolveLatestWorkCommit             func(ctx context.Context, sessionUUID, repoPath string) string
	NotifyRespawnBlockedByActiveSession func(ctx context.Context, caller, itemID, itemTitle string, currentStatus domain.BacklogStatus, activeSessionUUID string)
	ResolveRespawnBlockedActiveLogged   func(ctx context.Context, caller, itemID string)
	// SessionQuietPastStale reports a live session with no output past the stale threshold.
	SessionQuietPastStale func(sessionUUID string) bool
}

// DeliveryHandlers serves TriggerShipPR and GetBacklogItemShipStatus and runs the
// steering and hold logic. BacklogService embeds it, so the RPCs and setters are
// promoted unchanged.
type DeliveryHandlers struct {
	storage     *session.Storage
	shutdownCtx context.Context
	eventBus    func() *events.EventBus
	scopeOn     func() bool
	ruleLProbe  func() prset.LiveWorkProbe

	autoReopenAfterFailedReview         func(ctx context.Context, itemID string) error
	resolveLatestWorkCommit             func(ctx context.Context, sessionUUID, repoPath string) string
	notifyRespawnBlockedByActiveSession func(ctx context.Context, caller, itemID, itemTitle string, currentStatus domain.BacklogStatus, activeSessionUUID string)
	resolveRespawnBlockedActiveLogged   func(ctx context.Context, caller, itemID string)

	sessionQuietPastStale func(sessionUUID string) bool

	sessionSteerer sessionports.SessionSteerer
	// oneShotRunner drives TriggerShipPR; nil (the default) makes it return
	// CodeUnimplemented.
	oneShotRunner PRRunner

	// verdictSteer* override the verdict-delivery readiness poll (zero = defaults); tests only.
	verdictSteerPollInterval, verdictSteerReadyTimeout time.Duration
	// verdictSteerLatest maps itemID -> latest verdict key (see dispatchVerdictSteer).
	verdictSteerLatest sync.Map

	// steerDedup maps itemID -> lastSteerReason, the most recently delivered
	// PR-fix steer reason signature, when, and which session received it —
	// suppresses an exact-repeat steer within steerCooldown, but only for the
	// same session (a changed active work session is always treated as never
	// delivered — architecture review concern). In-memory only (see plan.md's
	// Pattern Decisions: bounded blast radius, no DB durability needed).
	steerDedup sync.Map
	// steerConflictDebounce maps itemID -> conflictDebounceState — the
	// two-consecutive-tick confirmation gate for a newly-appearing merge
	// conflict signal (pitfalls research §6, cli/cli#9583), also keyed by
	// session identity via conflictDebounceState's own pendingConflict.sessionUUID.
	steerConflictDebounce sync.Map
	// steerInFlight maps itemID -> struct{}, guarding SteerActiveSessionForPRFix
	// against two overlapping reconcile ticks racing to steer the same item
	// before steerDedup is updated. Mirrors BacklogService.spawnInFlight's
	// self-cleaning LoadOrStore/defer-Delete idiom.
	steerInFlight sync.Map
}

// New builds the handlers; SetSessionSteerer and SetOneShotRunner wire the late dependencies.
func New(d Deps) *DeliveryHandlers {
	return &DeliveryHandlers{
		storage:                             d.Storage,
		shutdownCtx:                         d.ShutdownCtx,
		eventBus:                            d.EventBus,
		scopeOn:                             d.ScopeOn,
		ruleLProbe:                          d.RuleLProbe,
		autoReopenAfterFailedReview:         d.AutoReopenAfterFailedReview,
		resolveLatestWorkCommit:             d.ResolveLatestWorkCommit,
		notifyRespawnBlockedByActiveSession: d.NotifyRespawnBlockedByActiveSession,
		resolveRespawnBlockedActiveLogged:   d.ResolveRespawnBlockedActiveLogged,
		sessionQuietPastStale:               d.SessionQuietPastStale,
	}
}

// SetSessionSteerer wires the optional session steerer used to inject a
// PR-fix problem description into an already-active session instead of
// skipping the respawn outright.
func (h *DeliveryHandlers) SetSessionSteerer(steerer sessionports.SessionSteerer) {
	h.sessionSteerer = steerer
}

// GetSessionSteerer returns the wired SessionSteerer, or nil if
// SetSessionSteerer was never called. Exists so server-package tests can
// assert real bootstrap wiring (dependencies.go) without exposing the
// field directly — mirrors SessionService.GetBacklogLifecycleListener's
// wiring-test-support role (pre-mortem.md P2 #5).
func (h *DeliveryHandlers) GetSessionSteerer() sessionports.SessionSteerer {
	return h.sessionSteerer
}

// resolveSteerFailedLogged clears an open StuckReasonSteerFailed row for
// itemID, logging (not returning) any storage error. Mirrors
// resolveRespawnBlockedActiveLogged for the opposite direction of "at most
// one of {SteerFailed, RespawnBlockedActive} open at a time." A prompt-cap row
// stays open: only a recovered PR clears it, so the owner is told once.
func (h *DeliveryHandlers) resolveSteerFailedLogged(ctx context.Context, caller, itemID string) {
	if h.storage == nil || h.promptCapOpen(ctx, itemID) {
		return
	}
	if _, err := h.storage.ResolveStuck(ctx, itemID, domain.StuckReasonSteerFailed); err != nil {
		log.Warn(fmt.Sprintf("[%s] ResolveStuck(steer_failed) failed", caller), "item", itemID, "error", err)
	}
}

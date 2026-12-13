package quota

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	quotalog "github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func newTestQuotaGate(cfg config.QuotaConfig, store *svctest.FakeTokenStore, poller *svctest.MockInstancePoller, ctrl *svctest.CountingFeatureController, bus *events.EventBus) *QuotaGate {
	return NewQuotaGate(func() config.QuotaConfig { return cfg }, store, poller, ctrl, bus, testPorts)
}

// ---------------------------------------------------------------------------
// RateLimitAggregate
// ---------------------------------------------------------------------------

func TestRateLimitAggregate_should_ReportRecent_When_EventWithinWindow(t *testing.T) {
	t.Parallel()
	now := time.Now()
	agg := RateLimitAggregate{}
	agg.recordRateLimitEvent(now.Add(-10 * time.Minute))

	if !agg.hasRecentRateLimitEvent(now, 30*time.Minute) {
		t.Error("hasRecentRateLimitEvent(30m window) = false, want true")
	}
	if agg.hasRecentRateLimitEvent(now, 5*time.Minute) {
		t.Error("hasRecentRateLimitEvent(5m window) = true, want false (event is 10m old)")
	}
}

func TestRateLimitAggregate_should_ReportNotRecent_When_NoEventRecorded(t *testing.T) {
	t.Parallel()
	agg := RateLimitAggregate{}
	if agg.hasRecentRateLimitEvent(time.Now(), 30*time.Minute) {
		t.Error("hasRecentRateLimitEvent = true, want false (no event ever recorded)")
	}
}

// ---------------------------------------------------------------------------
// QuotaGate constructor
// ---------------------------------------------------------------------------

func TestNewQuotaGate_should_ReturnZeroStateGate_When_Constructed(t *testing.T) {
	t.Parallel()
	store := &svctest.FakeTokenStore{}
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{}
	bus := events.NewEventBus(10)

	qg := newTestQuotaGate(config.QuotaConfig{}, store, poller, ctrl, bus)

	if qg.IsPausedByQuota() {
		t.Error("IsPausedByQuota() = true, want false on a fresh gate")
	}
}

// ---------------------------------------------------------------------------
// Reconcile — hard override, soft threshold, resume, hard-blocks-resume
// ---------------------------------------------------------------------------

func TestReconcile_should_DisableBacklogImmediately_When_HardSignalActive(t *testing.T) {
	t.Parallel()
	store := &svctest.FakeTokenStore{}
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true

	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.RecordRateLimitEvent(time.Now().Add(-1 * time.Minute))

	qg.Reconcile(context.Background())

	if ctrl.DisableCalls != 1 {
		t.Errorf("disableCalls = %d, want 1", ctrl.DisableCalls)
	}
	if !qg.IsPausedByQuota() {
		t.Error("IsPausedByQuota() = false, want true")
	}
}

func TestReconcile_should_RequireConsecutiveTicksBeforePausingOrResuming_When_SoftThresholdCrossed(t *testing.T) {
	t.Parallel()
	store := &svctest.FakeTokenStore{Results: nil} // no usage data; budget below drives PctRemaining via computeHeadroom
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.ConsecutiveTicksToPause = 2
	cfg.PauseBelowHeadroomPct = 20.0
	cfg.AssumedWindowTokenBudget = 1000

	// Drive PctRemaining to 10.0 (below the 20.0 threshold): budget=1000, used=900.
	store.Results = svctest.FakeResultsWithUsage(900)
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)

	qg.Reconcile(context.Background())
	if ctrl.DisableCalls != 0 {
		t.Fatalf("disableCalls after 1st below-threshold tick = %d, want 0", ctrl.DisableCalls)
	}

	qg.Reconcile(context.Background())
	if ctrl.DisableCalls != 1 {
		t.Fatalf("disableCalls after 2nd consecutive below-threshold tick = %d, want 1", ctrl.DisableCalls)
	}
}

func TestReconcile_should_ResumeAfterConsecutiveTicksAboveMargin_When_PausedByQuota(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: false}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.PauseBelowHeadroomPct = 20.0
	cfg.ResumeMarginPct = 15.0
	cfg.ConsecutiveTicksToResume = 3
	cfg.AssumedWindowTokenBudget = 1000

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(0)} // 100% headroom, well above 35 threshold

	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.state.pausedByQuota = true
	v := false
	qg.state.lastSetEnabled = &v

	qg.Reconcile(context.Background())
	qg.Reconcile(context.Background())
	if ctrl.EnableCalls != 0 {
		t.Fatalf("enableCalls after 2 healthy ticks = %d, want 0 (need 3 consecutive)", ctrl.EnableCalls)
	}

	qg.Reconcile(context.Background())
	if ctrl.EnableCalls != 1 {
		t.Fatalf("enableCalls after 3rd consecutive healthy tick = %d, want 1", ctrl.EnableCalls)
	}
}

func TestReconcile_should_NeverCallEnable_When_HardSignalStillActiveAcrossMultipleResumeEligibleTicks(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: false}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.PauseBelowHeadroomPct = 20.0
	cfg.ResumeMarginPct = 15.0
	cfg.ConsecutiveTicksToResume = 3
	cfg.AssumedWindowTokenBudget = 1000
	cfg.RateLimitWindowMinutes = 30

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(0)} // healthy headroom every tick

	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.state.pausedByQuota = true
	v := false
	qg.state.lastSetEnabled = &v
	qg.RecordRateLimitEvent(time.Now()) // hard signal active

	for i := 0; i < 5; i++ {
		qg.Reconcile(context.Background())
	}
	if ctrl.EnableCalls != 0 {
		t.Fatalf("enableCalls while hard signal active = %d, want 0 across all 5 ticks", ctrl.EnableCalls)
	}

	// Clear the hard signal (older than the window) and run a fresh consecutive run.
	qg.mu.Lock()
	qg.rateLimits.LastEventAt = time.Now().Add(-time.Hour)
	qg.mu.Unlock()

	for i := 0; i < 3; i++ {
		qg.Reconcile(context.Background())
	}
	if ctrl.EnableCalls != 1 {
		t.Errorf("enableCalls after hard signal clears + fresh consecutive run = %d, want 1", ctrl.EnableCalls)
	}
}

func TestReconcile_should_NeverAutoResume_When_BacklogWasManuallyDisabled(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: false} // manually disabled, pausedByQuota stays false
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.AssumedWindowTokenBudget = 1000

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(0)}
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)

	for i := 0; i < 10; i++ {
		qg.Reconcile(context.Background())
	}

	if ctrl.EnableCalls != 0 {
		t.Errorf("enableCalls = %d, want 0 (pausedByQuota is false — a manual disable must never be auto-resumed)", ctrl.EnableCalls)
	}
}

func TestReconcile_should_RepauseAndBypassCooldown_When_ManuallyReenabledWhileQuotaStillLow(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: false}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.PauseBelowHeadroomPct = 20.0
	cfg.ConsecutiveTicksToPause = 2
	cfg.ManualOverrideGraceMinutes = 10
	cfg.AssumedWindowTokenBudget = 1000

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(900)} // 10% remaining, below threshold
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.state.pausedByQuota = true
	vFalse := false
	qg.state.lastSetEnabled = &vFalse
	qg.state.lastPauseNotifyAt = time.Now().Add(-2 * time.Minute) // inside normal 5-min cooldown

	// Simulate a manual re-enable via the toggle, bypassing QuotaGate.
	ctrl.Enabled = true

	qg.Reconcile(context.Background()) // provenance detects the external change
	qg.Reconcile(context.Background()) // 2nd consecutive below-threshold tick re-pauses

	if ctrl.DisableCalls == 0 {
		t.Fatal("disableCalls = 0, want at least 1 (re-pause after manual re-enable)")
	}
	if qg.state.lastPauseNotifyAt.Before(time.Now().Add(-time.Second)) {
		// lastPauseNotifyAt should have been refreshed by the bypassed-cooldown notify.
		t.Error("lastPauseNotifyAt was not refreshed — expected notifyPaused to bypass cooldown via manualOverrideAt grace window")
	}
}

// ---------------------------------------------------------------------------
// Foreground throttle
// ---------------------------------------------------------------------------

func TestForegroundSessionActive_should_ReturnTrue_When_NonBacklogSessionIsActive(t *testing.T) {
	t.Parallel()
	instances := []*instance.Instance{
		instance.NewWithData(fields.Data{Category: "", Status: domain.Active}),
	}
	if !foregroundSessionActive(instances) {
		t.Error("foregroundSessionActive = false, want true")
	}
}

func TestForegroundSessionActive_should_ReturnFalse_When_OnlyBacklogOwnedSessionsAreActive(t *testing.T) {
	t.Parallel()
	instances := []*instance.Instance{
		instance.NewWithData(fields.Data{Category: instance.CategoryBacklog, Status: domain.Active}),
		instance.NewWithData(fields.Data{Category: instance.CategoryBacklog, Status: domain.Active}),
		instance.NewWithData(fields.Data{Category: instance.CategoryBacklog, Status: domain.Active}),
	}
	if foregroundSessionActive(instances) {
		t.Error("foregroundSessionActive = true, want false (all sessions are backlog-owned)")
	}
}

func TestShouldThrottleForeground_should_ExpireAfterDelay_When_NoForegroundActivityObservedForFullWindow(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{Instances: []*instance.Instance{
		instance.NewWithData(fields.Data{Category: "", Status: domain.Active}),
	}}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.ForegroundThrottleDelaySeconds = 300

	store := &svctest.FakeTokenStore{}
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)

	qg.Reconcile(context.Background())
	if !qg.ShouldThrottleForeground() {
		t.Fatal("ShouldThrottleForeground() = false immediately after observing foreground activity, want true")
	}

	// Simulate 5 more idle minutes elapsing (no foreground session) by manipulating
	// the internal deadline directly, since we can't sleep 5 real minutes in a test.
	qg.mu.Lock()
	qg.foregroundThrottleUntil = time.Now().Add(-time.Second)
	qg.mu.Unlock()

	poller.Instances = nil
	qg.Reconcile(context.Background())
	if qg.ShouldThrottleForeground() {
		t.Error("ShouldThrottleForeground() = true after the delay window with no foreground activity, want false")
	}
}

// ---------------------------------------------------------------------------
// Notifications
// ---------------------------------------------------------------------------

func TestNotifyPaused_should_IncludeObservedAndThresholdValues_When_SoftThresholdPauseFires(t *testing.T) {
	t.Parallel()
	bus := events.NewEventBus(10)
	subCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, id := bus.Subscribe(subCtx)
	defer bus.Unsubscribe(id)

	qg := newTestQuotaGate(config.QuotaConfig{}.QuotaConfigOrDefault(), &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, bus)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.PauseBelowHeadroomPct = 20.0

	qg.notifyPaused(cfg, "soft_threshold", HeadroomEstimate{PctRemaining: 15.0})

	select {
	case ev := <-ch:
		if !strings.Contains(ev.NotificationMessage, "15") || !strings.Contains(ev.NotificationMessage, "20") {
			t.Errorf("message = %q, want it to contain both observed (15) and threshold (20)", ev.NotificationMessage)
		}
		if ev.NotificationMetadata["type"] != quotaGatePausedType {
			t.Errorf("metadata[type] = %q, want %q", ev.NotificationMetadata["type"], quotaGatePausedType)
		}
		if ev.SessionID != quotaGateNotifierKey {
			t.Errorf("SessionID (itemID) = %q, want %q", ev.SessionID, quotaGateNotifierKey)
		}
	case <-time.After(time.Second):
		t.Fatal("no notification published")
	}
}

func TestNotifyPaused_should_SuppressRepeatedNotification_When_AlreadyPausedWithinCooldownAndNoManualOverride(t *testing.T) {
	t.Parallel()
	bus := events.NewEventBus(10)
	subCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, id := bus.Subscribe(subCtx)
	defer bus.Unsubscribe(id)

	qg := newTestQuotaGate(config.QuotaConfig{}.QuotaConfigOrDefault(), &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, bus)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	qg.state.lastPauseNotifyAt = time.Now().Add(-2 * time.Minute) // inside 5-min cooldown
	// manualOverrideAt left zero — no grace-window bypass.

	qg.notifyPaused(cfg, "hard_override", HeadroomEstimate{})

	select {
	case ev := <-ch:
		t.Fatalf("unexpected notification published within cooldown: %+v", ev)
	case <-time.After(200 * time.Millisecond):
		// Expected: no notification.
	}
}

func TestNotifyResumed_should_NeverIncludeETAOrCountdown_When_ResumeTransitionFires(t *testing.T) {
	t.Parallel()
	bus := events.NewEventBus(10)
	subCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, id := bus.Subscribe(subCtx)
	defer bus.Unsubscribe(id)

	qg := newTestQuotaGate(config.QuotaConfig{}.QuotaConfigOrDefault(), &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, bus)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()

	qg.notifyResumed(cfg, HeadroomEstimate{PctRemaining: 42.0})

	select {
	case ev := <-ch:
		if !strings.Contains(ev.NotificationMessage, "42") {
			t.Errorf("message = %q, want it to contain the recovered value (42)", ev.NotificationMessage)
		}
		if !strings.Contains(ev.NotificationMessage, "automatically") {
			t.Errorf("message = %q, want it to say resumption is automatic", ev.NotificationMessage)
		}
		for _, forbidden := range []string{"AM", "PM", "in 5 minutes", "in 10 minutes", "ETA"} {
			if strings.Contains(ev.NotificationMessage, forbidden) {
				t.Errorf("message = %q, must not contain a time-of-day/countdown phrase %q", ev.NotificationMessage, forbidden)
			}
		}
		if ev.NotificationMetadata["type"] != quotaGateResumedType {
			t.Errorf("metadata[type] = %q, want %q", ev.NotificationMetadata["type"], quotaGateResumedType)
		}
	case <-time.After(time.Second):
		t.Fatal("no notification published")
	}
}

func TestQuotaGate_should_PublishNotificationOnRealEventBus_When_TransitionOccurs(t *testing.T) {
	t.Parallel()
	bus := events.NewEventBus(10)
	subCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, id := bus.Subscribe(subCtx)
	defer bus.Unsubscribe(id)

	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true

	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, poller, ctrl, bus)
	qg.RecordRateLimitEvent(time.Now())

	qg.Reconcile(context.Background())

	select {
	case ev := <-ch:
		if ev.NotificationTitle != "Backlog Automation Paused" {
			t.Errorf("title = %q, want %q", ev.NotificationTitle, "Backlog Automation Paused")
		}
	case <-time.After(time.Second):
		t.Fatal("no notification observed on the real event bus")
	}
}

// ---------------------------------------------------------------------------
// Non-goal safeguard: pause never touches session-instance-scoped state.
// ---------------------------------------------------------------------------

// TestReconcile_should_OnlyCallFeatureControllerDisable_When_PausingForQuota
// verifies the pause path calls FeatureController.Disable() exactly once.
// The broader Non-Goal ("never kill an in-flight session, only stop new
// dispatch") is a structural guarantee, not a runtime one: FeatureController
// (session_service.go) has exactly three methods — Enable, Disable,
// IsEnabled — none of them session-instance-scoped, and QuotaGate's only
// other dependencies (InstancePoller.GetInstances, tokens.TokenStoreReader)
// are read-only. A spy asserting "no session-stop method was called" would
// be vacuously true regardless of correctness, since QuotaGate has no
// reference to any such method in the first place — the type system already
// forecloses it, so this test only needs to pin the one real, checkable
// behavior: Disable() fires exactly once per pause.
func TestReconcile_should_OnlyCallFeatureControllerDisable_When_PausingForQuota(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{Instances: []*instance.Instance{
		instance.NewWithData(fields.Data{Category: "", Status: domain.Active}),
	}}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true

	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, poller, ctrl, bus)
	qg.RecordRateLimitEvent(time.Now())

	qg.Reconcile(context.Background())

	if ctrl.DisableCalls != 1 {
		t.Fatalf("disableCalls = %d, want exactly 1", ctrl.DisableCalls)
	}
}

// TestReconcile_should_ResetHysteresisCounters_When_HardOverrideFires is the
// architecture-review BLOCKER regression guard: plan.md Task 2.1.2a requires
// the hard-override disable branch to reset both consecutiveBelow/Above
// counters, since the hard override bypasses them entirely. Without the
// reset, a soft-threshold near-miss (consecutiveBelow left nonzero by an
// interrupted run) can survive a hard-override pause and cause a premature
// re-pause on the very first tick after a later manual re-enable, instead of
// requiring a fresh ConsecutiveTicksToPause run.
func TestReconcile_should_ResetHysteresisCounters_When_HardOverrideFires(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.ConsecutiveTicksToPause = 2
	cfg.PauseBelowHeadroomPct = 20.0
	cfg.AssumedWindowTokenBudget = 1000

	// Drive one below-threshold tick first, leaving a stale consecutiveBelow==1
	// (not yet enough to trigger the soft-threshold pause on its own).
	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(900)} // 10% remaining
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.Reconcile(context.Background())
	qg.mu.Lock()
	stale := qg.state.consecutiveBelow
	qg.mu.Unlock()
	if stale != 1 {
		t.Fatalf("test precondition failed: consecutiveBelow = %d after one below-threshold tick, want 1", stale)
	}

	// Now the hard signal fires, disabling immediately and — per the fix —
	// resetting both counters rather than leaving the stale 1 in place.
	qg.RecordRateLimitEvent(time.Now())
	qg.Reconcile(context.Background())

	qg.mu.Lock()
	below, above := qg.state.consecutiveBelow, qg.state.consecutiveAbove
	qg.mu.Unlock()
	if below != 0 || above != 0 {
		t.Errorf("consecutiveBelow=%d consecutiveAbove=%d after hard-override disable, want both 0", below, above)
	}
	if ctrl.DisableCalls != 1 {
		t.Fatalf("disableCalls = %d, want 1", ctrl.DisableCalls)
	}
}

// ---------------------------------------------------------------------------
// StatusDetail — the exact string shipped to the Settings > Feature Flags UI.
// ---------------------------------------------------------------------------

func TestStatusDetail_should_ReturnEmpty_When_HealthyAndCalibrated(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.AssumedWindowTokenBudget = 1000 // calibrated, so no "reactive-only mode" text either
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))

	if got := qg.StatusDetail(); got != "" {
		t.Errorf("StatusDetail() = %q, want empty (healthy, unthrottled, calibrated)", got)
	}
}

func TestStatusDetail_should_MentionHardOverrideReason_When_PausedByHardSignal(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.RateLimitWindowMinutes = 30
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))
	qg.state.pausedByQuota = true
	qg.state.lastPauseReason = reasonHardOverride

	got := qg.StatusDetail()
	if !strings.Contains(got, "usage limit") || !strings.Contains(got, "30") {
		t.Errorf("StatusDetail() = %q, want it to mention the usage-limit reason and the 30-minute window", got)
	}
}

func TestStatusDetail_should_IncludeObservedAndThresholdPct_When_PausedBySoftThreshold(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.PauseBelowHeadroomPct = 20.0
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))
	qg.state.pausedByQuota = true
	qg.state.lastPauseReason = reasonSoftThreshold
	qg.state.lastEstimate = HeadroomEstimate{PctRemaining: 15.0}

	got := qg.StatusDetail()
	if !strings.Contains(got, "15") || !strings.Contains(got, "20") {
		t.Errorf("StatusDetail() = %q, want it to contain both the observed (15) and threshold (20) percentages", got)
	}
}

func TestStatusDetail_should_MentionThrottled_When_ForegroundThrottleActive(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))
	qg.foregroundThrottleUntil = time.Now().Add(time.Minute)

	got := qg.StatusDetail()
	if !strings.Contains(strings.ToLower(got), "throttled") {
		t.Errorf("StatusDetail() = %q, want it to mention throttling", got)
	}
}

func TestStatusDetail_should_MentionUncalibrated_When_EnabledWithZeroBudget(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.AssumedWindowTokenBudget = 0 // the shipped default
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))

	got := qg.StatusDetail()
	if !strings.Contains(strings.ToLower(got), "reactive-only") {
		t.Errorf("StatusDetail() = %q, want it to mention reactive-only mode (pre-mortem Failure #1)", got)
	}
}

// ---------------------------------------------------------------------------
// Reconcile — uncalibrated/loading path (the shipped default: AssumedWindowTokenBudget=0).
// ---------------------------------------------------------------------------

func TestReconcile_should_NeverActOrTouchHysteresis_When_Uncalibrated(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	// AssumedWindowTokenBudget left at 0 (default) — the soft signal is inert.

	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, poller, ctrl, bus)
	// Seed a nonzero counter to prove the uncalibrated path resets it.
	qg.state.consecutiveBelow = 1

	for i := 0; i < 5; i++ {
		qg.Reconcile(context.Background())
	}

	if ctrl.DisableCalls != 0 || ctrl.EnableCalls != 0 {
		t.Errorf("disableCalls=%d enableCalls=%d, want both 0 — uncalibrated budget must never drive a decision", ctrl.DisableCalls, ctrl.EnableCalls)
	}
	qg.mu.Lock()
	below := qg.state.consecutiveBelow
	qg.mu.Unlock()
	if below != 0 {
		t.Errorf("consecutiveBelow = %d, want 0 (uncalibrated tick must reset a stale counter)", below)
	}
}

func TestReconcile_should_NeverActOrTouchHysteresis_When_TokenStoreIsLoading(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.AssumedWindowTokenBudget = 1000 // calibrated, but the store is still loading below

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(900), Loading: true}
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	qg.state.consecutiveBelow = 1

	qg.Reconcile(context.Background())

	if ctrl.DisableCalls != 0 {
		t.Errorf("disableCalls = %d, want 0 — a loading token store must never read as artificially healthy or trigger a decision", ctrl.DisableCalls)
	}
	qg.mu.Lock()
	below := qg.state.consecutiveBelow
	qg.mu.Unlock()
	if below != 0 {
		t.Errorf("consecutiveBelow = %d, want 0 (loading tick must reset a stale counter)", below)
	}
}

// ---------------------------------------------------------------------------
// Provenance regression: lastSetEnabled must sync immediately, not just on
// QuotaGate's own next disable()/enable() call.
// ---------------------------------------------------------------------------

func TestReconcile_should_DetectManualOverrideOnlyOnce_When_ExternalStateStaysChangedAcrossMultipleTicks(t *testing.T) {
	t.Parallel()
	poller := &svctest.MockInstancePoller{}
	ctrl := &svctest.CountingFeatureController{Enabled: false}
	bus := events.NewEventBus(10)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	cfg.AssumedWindowTokenBudget = 1000
	cfg.ConsecutiveTicksToPause = 100 // never reached — isolates the provenance behavior alone

	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(0)} // healthy headroom, no pause pressure
	qg := newTestQuotaGate(cfg, store, poller, ctrl, bus)
	v := true
	qg.state.lastSetEnabled = &v // QuotaGate believes it last left backlog enabled

	// External actor disables backlog directly (never through QuotaGate).
	ctrl.Enabled = false

	qg.Reconcile(context.Background())
	qg.mu.Lock()
	firstOverrideAt := qg.state.manualOverrideAt
	qg.mu.Unlock()
	if firstOverrideAt.IsZero() {
		t.Fatal("manualOverrideAt was not set on the first tick after the external change")
	}

	// Wait long enough that a re-detection (bug) would produce an observably
	// later timestamp than a correctly-latched-once one.
	svctest.WaitClockPast(t, firstOverrideAt, 2*time.Millisecond)
	qg.Reconcile(context.Background())

	qg.mu.Lock()
	secondOverrideAt := qg.state.manualOverrideAt
	qg.mu.Unlock()
	if !secondOverrideAt.Equal(firstOverrideAt) {
		t.Errorf("manualOverrideAt changed on a second tick with no new external change (%v -> %v) — provenance must only fire once per external change, not every tick", firstOverrideAt, secondOverrideAt)
	}
}

// ---------------------------------------------------------------------------
// Story 2.1.2 — resume on disable, legible status text, effective-config log.
// ---------------------------------------------------------------------------

// captureQuotaSlog swaps the package slog default for a buffer; callers must not
// be t.Parallel (the seam is process-global).
func captureQuotaSlog(t *testing.T) *quotalog.SyncBuffer {
	t.Helper()
	buf := &quotalog.SyncBuffer{}
	prev := quotalog.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { quotalog.SetSlogDefaultForTest(prev) })
	return buf
}

func TestQuotaGateReconcile_ResumesBacklogOnce_WhenGateDisabledWhilePaused(t *testing.T) {
	buf := captureQuotaSlog(t)
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault() // Enabled=false: the operator just switched the gate off
	ctrl := &svctest.CountingFeatureController{Enabled: false}
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, ctrl, events.NewEventBus(1))
	qg.state.pausedByQuota = true
	v := false
	qg.state.lastSetEnabled = &v

	qg.Reconcile(context.Background())
	qg.Reconcile(context.Background()) // second tick must not re-enable

	if ctrl.EnableCalls != 1 {
		t.Errorf("enableCalls = %d, want 1", ctrl.EnableCalls)
	}
	if qg.IsPausedByQuota() {
		t.Error("pausedByQuota = true after resume, want false")
	}
	if !strings.Contains(buf.String(), "quota gate disabled while paused; resuming backlog") {
		t.Errorf("log missing resume line, got: %s", buf.String())
	}
}

func TestQuotaGateReconcile_LeavesBacklogAlone_WhenGateDisabledAndNotPausedByQuota(t *testing.T) {
	ctrl := &svctest.CountingFeatureController{Enabled: false} // a human turned it off
	qg := newTestQuotaGate(config.QuotaConfig{}.QuotaConfigOrDefault(), &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, ctrl, events.NewEventBus(1))

	qg.Reconcile(context.Background())

	if ctrl.EnableCalls != 0 {
		t.Errorf("enableCalls = %d, want 0 (manual disable must stay disabled)", ctrl.EnableCalls)
	}
}

func TestQuotaGateReconcile_UsesNewBudgetWithoutRestart_WhenConfigUpdatedViaRpc(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	ctrl := &svctest.CountingFeatureController{Enabled: true}
	store := &svctest.FakeTokenStore{Results: svctest.FakeResultsWithUsage(4_500_000)} // 10% of a 5M budget remains
	qg := NewQuotaGate(func() config.QuotaConfig { return config.LoadConfig().Quota.QuotaConfigOrDefault() },
		store, &svctest.MockInstancePoller{}, ctrl, events.NewEventBus(10), testPorts)
	v := true
	qg.state.lastSetEnabled = &v

	_, err := updateQuota(t, &sessionv1.QuotaSettings{Enabled: proto.Bool(true)})
	require.NoError(t, err)
	qg.Reconcile(context.Background())
	qg.Reconcile(context.Background())
	if ctrl.DisableCalls != 0 {
		t.Fatalf("disableCalls = %d with no budget set, want 0 (reactive-only)", ctrl.DisableCalls)
	}

	_, err = updateQuota(t, &sessionv1.QuotaSettings{AssumedWindowTokenBudget: proto.Int64(5_000_000)})
	require.NoError(t, err)
	qg.Reconcile(context.Background())
	qg.Reconcile(context.Background()) // default ConsecutiveTicksToPause = 2

	if ctrl.DisableCalls != 1 {
		t.Errorf("disableCalls = %d after RPC set 5M budget, want 1 (new budget applied without restart)", ctrl.DisableCalls)
	}
}

func TestStatusDetail_should_PointToSettingsPage_When_EnabledWithZeroBudget(t *testing.T) {
	t.Parallel()
	cfg := config.QuotaConfig{}.QuotaConfigOrDefault()
	cfg.Enabled = true
	qg := newTestQuotaGate(cfg, &svctest.FakeTokenStore{}, &svctest.MockInstancePoller{}, &svctest.CountingFeatureController{}, events.NewEventBus(1))

	got := qg.StatusDetail()
	if strings.Contains(got, "config.json") || !strings.Contains(got, "Settings > Backlog quota") {
		t.Errorf("StatusDetail() = %q, want it to point at Settings > Backlog quota, not config.json", got)
	}
}

func TestLogQuotaEffectiveConfig_IncludesEveryValueAndMode_WhenProactive(t *testing.T) {
	buf := captureQuotaSlog(t)

	LogQuotaEffectiveConfig("Using quota gate config", config.QuotaConfig{
		Enabled: true, PauseBelowHeadroomPct: 30, AssumedWindowTokenBudget: 5_000_000,
	})

	out := buf.String()
	for _, want := range []string{
		"mode=proactive", "enabled=true",
		"pause_below_headroom_pct=30", `resume_margin_pct="15 (default)"`,
		"assumed_window_token_budget=5000000",
		`consecutive_ticks_to_pause="2 (default)"`, `consecutive_ticks_to_resume="3 (default)"`,
		`rate_limit_window_minutes="30 (default)"`, `manual_override_grace_minutes="10 (default)"`,
		`foreground_throttle_delay_seconds="300 (default)"`, `default_cost_budget_threshold_usd="off (default)"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log line missing %s; got: %s", want, out)
		}
	}
}

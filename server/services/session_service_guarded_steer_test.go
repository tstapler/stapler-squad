package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/prs"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// guardedSteerRecorder fakes the verify and write hooks and records their order.
type guardedSteerRecorder struct {
	order     []string
	writes    int
	verifyErr error
	writeErr  error
}

func (r *guardedSteerRecorder) install(svc *SessionService, ready notReadyReason, clk *svctest.FakeGuardClock) {
	svc.guardedSteer.guard.SetClock(clk.Now)
	svc.guardedSteer.ready = func(*instance.Instance) notReadyReason { return ready }
	svc.guardedSteer.verifyPane = func(context.Context, *instance.Instance) error {
		r.order = append(r.order, "verify")
		return r.verifyErr
	}
	svc.guardedSteer.write = func(context.Context, *instance.Instance, string) error {
		r.order = append(r.order, "write")
		r.writes++
		return r.writeErr
	}
}

func newGuardedSteerFixture(t *testing.T, ready notReadyReason) (*SessionService, *instance.Instance, *guardedSteerRecorder, *svctest.FakeGuardClock) {
	t.Helper()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	inst := instance.NewWithData(fields.Data{
		Title:     "guarded-steer-session",
		Program:   "claude",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})
	svctest.AddInstanceToPoller(fix.poller, inst)
	rec := &guardedSteerRecorder{}
	clk := &svctest.FakeGuardClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	rec.install(fix.svc, ready, clk)
	return fix.svc, inst, rec, clk
}

func TestSteerInstanceGuarded_should_WriteOnce_When_IdleAndPaneOwned(t *testing.T) {
	svc, inst, rec, _ := newGuardedSteerFixture(t, notReadyNone)

	out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")

	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out)
	assert.Equal(t, 1, rec.writes)
}

func TestSteerInstanceGuarded_should_CallVerifyPaneOwnershipExactlyOncePerWriteBeforeWrite_When_InstanceIdle(t *testing.T) {
	svc, inst, rec, _ := newGuardedSteerFixture(t, notReadyNone)

	_, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, []string{"verify", "write"}, rec.order)

	// Same through the UUID entry on a distinct signature.
	rec.order = nil
	out, err := svc.SteerSessionGuarded(context.Background(), inst.GetStableID(), "sigB", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out)
	assert.Equal(t, []string{"verify", "write"}, rec.order)
}

func TestSteerInstanceGuarded_should_WriteZeroBytesAndNotRecord_When_PaneOwnershipMismatch(t *testing.T) {
	svc, inst, rec, _ := newGuardedSteerFixture(t, notReadyNone)
	rec.verifyErr = errors.New("pane ownership mismatch")

	out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.Error(t, err)
	assert.Equal(t, access.SteerFailed, out)
	assert.Zero(t, rec.writes)

	out, err = svc.SteerSessionGuarded(context.Background(), inst.GetStableID(), "sigB", "msg")
	require.Error(t, err)
	assert.Equal(t, access.SteerFailed, out)
	assert.Zero(t, rec.writes)

	// Identity fixed: a retry of the same signature delivers exactly once after the 10s cooldown.
	rec.verifyErr = nil
	rec.order = nil
	svc.guardedSteer.guard.SetClock(func() time.Time { return time.Date(2026, 1, 1, 0, 0, 11, 0, time.UTC) })
	out, err = svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out)
	assert.Equal(t, 1, rec.writes)
}

func TestSteerInstanceGuarded_should_ReleaseWithFailureAndSkipDuplicateRecord_When_PaneOwnershipMismatch(t *testing.T) {
	svc, inst, rec, clk := newGuardedSteerFixture(t, notReadyNone)
	rec.verifyErr = errors.New("pane ownership mismatch")
	_, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.Error(t, err)
	rec.verifyErr = nil

	clk.Advance(5 * time.Second)
	out, _ := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	assert.Equal(t, access.SteerCoolingDown, out, "inside the 10s failure cooldown; must not read as already delivered")

	clk.Advance(6 * time.Second)
	out, err = svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out, "cooldown, not the 60s delivery window, applied")
}

func TestSteerInstanceGuarded_should_NotVerifyWriteOrRecord_When_NotReady(t *testing.T) {
	for name, tc := range map[string]struct {
		reason notReadyReason
		want   access.SteerOutcome
	}{
		"busy":             {notReadyBusy, access.SteerBusy},
		"no status source": {notReadyNoStatusSource, access.SteerNoStatusSource},
	} {
		t.Run(name, func(t *testing.T) {
			svc, inst, rec, _ := newGuardedSteerFixture(t, tc.reason)

			out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")

			require.NoError(t, err)
			assert.Equal(t, tc.want, out)
			assert.Empty(t, rec.order)

			// Not-ready leaves no cooldown behind: once idle, the same signature delivers.
			svc.guardedSteer.ready = func(*instance.Instance) notReadyReason { return notReadyNone }
			out, err = svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
			require.NoError(t, err)
			assert.Equal(t, access.SteerDelivered, out)
		})
	}
}

func TestSteerInstanceGuarded_should_ReturnGuardBusyOrDuplicateWithoutWrite_When_ClaimedOrJustDelivered(t *testing.T) {
	svc, inst, rec, _ := newGuardedSteerFixture(t, notReadyNone)
	_, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)

	out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDuplicate, out)
	assert.Equal(t, 1, rec.writes)

	release, g := svc.guardedSteer.guard.TryBegin(inst.GetStableID(), "sigZ")
	require.Equal(t, access.GuardOK, g)
	defer release(false)
	out, err = svc.SteerInstanceGuarded(context.Background(), inst, "sigB", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerGuardBusy, out)
	assert.Equal(t, 1, rec.writes)
}

func TestSteerSessionGuarded_should_ReturnNotTrackedWithoutWrite_When_FindLiveInstanceNil(t *testing.T) {
	svc, _, rec, _ := newGuardedSteerFixture(t, notReadyNone)

	out, err := svc.SteerSessionGuarded(context.Background(), "no-such-session", "sigA", "msg")

	require.NoError(t, err)
	assert.Equal(t, access.SteerNotTracked, out)
	assert.Zero(t, rec.writes)
}

func TestSteerInstanceGuarded_should_ReleaseClaim_When_WritePanics(t *testing.T) {
	svc, inst, _, _ := newGuardedSteerFixture(t, notReadyNone)
	svc.guardedSteer.write = func(context.Context, *instance.Instance, string) error { panic("boom") }

	require.Panics(t, func() {
		_, _ = svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	})

	svc.guardedSteer.write = func(context.Context, *instance.Instance, string) error { return nil }
	out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigB", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out, "a panic must not leave the session GuardBusy")
}

func TestSteerOutcome_should_NotBeDelivered_When_ZeroValue(t *testing.T) {
	var o access.SteerOutcome
	assert.Equal(t, access.SteerUnspecified, o)
	assert.NotEqual(t, access.SteerDelivered, o)
}

func TestSteerOutcome_String_should_NameEveryOutcome(t *testing.T) {
	for o, want := range map[access.SteerOutcome]string{
		access.SteerUnspecified: "unspecified", access.SteerDelivered: "delivered", access.SteerGuardBusy: "guard_busy",
		access.SteerDuplicate: "duplicate", access.SteerCoolingDown: "cooling_down", access.SteerBusy: "busy", access.SteerNoStatusSource: "no_status_source",
		access.SteerNotTracked: "not_tracked", access.SteerFailed: "failed", access.SteerOutcome(99): "SteerOutcome(99)",
	} {
		assert.Equal(t, want, o.String())
	}
}

const guardedSteerWatchPR = githubpkg.LinkKey("github.com/o/r#7")

func TestSteerSessionGuarded_should_ReturnDuplicate_When_PRWatchSignatureRepeatsWithinWindow(t *testing.T) {
	svc, inst, rec, _ := newGuardedSteerFixture(t, notReadyNone)
	sig := prs.PRWatchGuardSignature(guardedSteerWatchPR, prs.PRWatchKindCI)

	out, err := svc.SteerSessionGuarded(context.Background(), inst.GetStableID(), sig, "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out)

	out, err = svc.SteerSessionGuarded(context.Background(), inst.GetStableID(), sig, "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDuplicate, out)
	assert.Equal(t, 1, rec.writes)

	// A manual-nudge style signature for the same PR and reason also dedupes.
	out, err = svc.SteerSessionGuarded(context.Background(), inst.GetStableID(),
		access.GuardSignature(guardedSteerWatchPR, access.ReasonSetSignature("FAILING_CHECKS")), "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDuplicate, out)
}

func TestSteerInstanceGuarded_should_NotResend_When_TheWriteIsUnconfirmed(t *testing.T) {
	svc, inst, rec, clk := newGuardedSteerFixture(t, notReadyNone)
	rec.writeErr = fmt.Errorf("timed out: %w", access.ErrSteerUnconfirmed)

	out, err := svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.ErrorIs(t, err, access.ErrSteerUnconfirmed)
	assert.Equal(t, access.SteerFailed, out, "unconfirmed is not reported as delivered")

	clk.T = clk.T.Add(30 * time.Second)
	out, err = svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerCoolingDown, out, "held, never acknowledged as a duplicate")
	assert.Equal(t, 1, rec.writes)
}

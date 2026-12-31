package writelease_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/sendkeysguard"
	"github.com/tstapler/stapler-squad/session/writelease"
)

type fakeHolder struct {
	seed, title   string
	seeds, titles int
}

func (h *fakeHolder) LeaseSeedUUID() string     { h.seeds++; return h.seed }
func (h *fakeHolder) LeaseSessionTitle() string { h.titles++; return h.title }

func TestSlot_ShouldSeedTheOwnerOnceFromTheFirstUse_WhenTheZeroValueIsUsed(t *testing.T) {
	t.Parallel()
	firstUses := map[string]func(*writelease.Slot, writelease.Holder){
		"Owner":   func(s *writelease.Slot, h writelease.Holder) { s.Owner(h) },
		"SetFlag": func(s *writelease.Slot, h writelease.Holder) { s.SetFlag(h, &writelease.LeaseFlag{}) },
		"Try": func(s *writelease.Slot, h writelease.Holder) {
			l, ok := s.Try(h, writelease.LeaseWriterOther)
			require.True(t, ok)
			l.Release()
		},
		"Acquire": func(s *writelease.Slot, h writelease.Holder) {
			l, err := s.Acquire(context.Background(), h, writelease.LeaseWriterOther, 0)
			require.NoError(t, err)
			l.Release()
		},
	}
	for name, use := range firstUses {
		var slot writelease.Slot
		h := &fakeHolder{seed: "first"}
		use(&slot, h)
		h.seed = "second"
		assert.Equal(t, "first", slot.Owner(h), name)
		assert.Equal(t, 1, h.seeds, name)
		l, ok := slot.Try(h, writelease.LeaseWriterOther)
		require.True(t, ok, name)
		assert.Equal(t, "first", l.OwnerUUID(), name)
		l.Release()
	}
}

func TestSlot_ShouldGenerateAStableOwner_WhenTheHolderHasNoUUID(t *testing.T) {
	t.Parallel()
	var a, b writelease.Slot
	owner := a.Owner(&fakeHolder{})
	require.NotEmpty(t, owner)
	assert.Equal(t, owner, a.Owner(&fakeHolder{seed: "late"}))
	assert.NotEqual(t, owner, b.Owner(&fakeHolder{}))
}

func TestSlot_ShouldAnswerBusyNotTheContextError_WhenAZeroWaitAcquireFindsItHeld(t *testing.T) {
	t.Parallel()
	h := &fakeHolder{seed: "zero-wait"}
	var slot writelease.Slot
	held, ok := slot.Try(h, writelease.LeaseWriterOther)
	require.True(t, ok)
	t.Cleanup(held.Release)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Repeated: a zero-length timer racing ctx.Done would pick busy only some of the time.
	for range 100 {
		_, err := slot.Acquire(ctx, h, writelease.LeaseWriterOther, 0)
		require.ErrorIs(t, err, writelease.ErrLeaseBusy, "a zero wait is a Try")
	}
}

func TestSlot_ShouldNeverTakeTheSlot_WhenAcquiringWithTheFlagOff(t *testing.T) {
	t.Parallel()
	h := &fakeHolder{seed: "off"}
	var slot writelease.Slot
	flag := &writelease.LeaseFlag{}
	flag.SetEnabled(false)
	slot.SetFlag(h, flag)

	a, err := slot.Acquire(context.Background(), h, writelease.LeaseWriterMCP, 0)
	require.NoError(t, err)
	t.Cleanup(a.Release)
	flag.SetEnabled(true)
	b, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok, "a lease taken with the flag off serializes nothing")
	b.Release()
}

func TestScanWedgedLeases_ShouldLeaveAnEpisodeUnseen_WhenIncludeRejectsIt(t *testing.T) {
	t.Parallel()
	h := &fakeHolder{seed: "rejected"}
	var slot writelease.Slot
	l, ok := slot.Try(h, writelease.LeaseWriterReply)
	require.True(t, ok)
	t.Cleanup(l.Release)
	at := l.AcquiredAtForTest().Add(writelease.LeaseWedgeWarnAfter)
	mine := func(other writelease.Holder) bool { return other == writelease.Holder(h) }

	assert.Empty(t, writelease.ScanWedgedLeases(at, writelease.LeaseWedgeWarnAfter, func(writelease.Holder) bool { return false }))
	assert.Zero(t, h.titles, "a rejected holder is not logged")
	assert.Len(t, writelease.ScanWedgedLeases(at, writelease.LeaseWedgeWarnAfter, mine), 1, "still a first sighting")
}

func TestHeldLease_ShouldReturnAtOnceAndFreeNothingTwice_WhenReleasedAgain(t *testing.T) {
	t.Parallel()
	h := &fakeHolder{seed: "twice"}
	var slot writelease.Slot
	l, ok := slot.Try(h, writelease.LeaseWriterOther)
	require.True(t, ok)

	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Release()
		l.Release()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a second Release blocked")
	}

	next, ok := slot.Try(h, writelease.LeaseWriterOther)
	require.True(t, ok)
	defer next.Release()
	_, ok = slot.Try(h, writelease.LeaseWriterOther)
	assert.False(t, ok, "the repeated Release must not have freed the next holder's slot")
}

// Not parallel: it flips the process-wide DefaultLeaseFlag.
func TestSlot_ShouldFollowDefaultLeaseFlagUnlessOneIsInjected_WhenAcquiring(t *testing.T) {
	writelease.DefaultLeaseFlag.SetEnabled(false)
	t.Cleanup(func() { writelease.DefaultLeaseFlag.SetEnabled(true) })
	h := &fakeHolder{seed: "flag"}
	var slot writelease.Slot
	a, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok)
	b, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok, "default off: non-exclusive")
	a.Release()
	b.Release()

	slot.SetFlag(h, &writelease.LeaseFlag{})
	c, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok)
	_, ok = slot.Try(h, writelease.LeaseWriterMCP)
	assert.False(t, ok, "the injected flag wins over the default")
	c.Release()

	slot.SetFlag(h, nil)
	d, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok)
	e, ok := slot.Try(h, writelease.LeaseWriterMCP)
	require.True(t, ok, "nil restores the default")
	d.Release()
	e.Release()
}

func TestScanWedgedLeases_ShouldHandBackTheHolderAndReadItsTitle_WhenALeaseIsWedged(t *testing.T) {
	t.Parallel()
	h := &fakeHolder{seed: "wedge", title: "stuck"}
	var slot writelease.Slot
	l, ok := slot.Try(h, writelease.LeaseWriterReply)
	require.True(t, ok)
	t.Cleanup(l.Release)

	got := writelease.ScanWedgedLeases(l.AcquiredAtForTest().Add(writelease.LeaseWedgeWarnAfter), writelease.LeaseWedgeWarnAfter,
		func(other writelease.Holder) bool { return other == writelease.Holder(h) })
	require.Len(t, got, 1)
	assert.Same(t, h, got[0].Holder)
	assert.Equal(t, writelease.LeaseWriterReply, got[0].Writer)
	assert.Equal(t, writelease.LeaseWedgeWarnAfter, got[0].Held)
	assert.Equal(t, 1, h.titles, "the WARN names the session")
}

func TestVerifyPaneOwnership_ShouldRefuse_WhenThereIsNoTmuxIdentityOrNoSuchPane(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		id   writelease.PaneIdentity
		want string
	}{
		"no owner": {writelease.PaneIdentity{SessionUUID: "s1", TmuxName: "x"}, "session s1 has no tmux identity"},
		"no name":  {writelease.PaneIdentity{SessionUUID: "s2", PaneOwner: "p"}, "session s2 has no tmux identity"},
		"no pane": {
			writelease.PaneIdentity{SessionUUID: "s3", PaneOwner: "p", TmuxName: "ssq-writelease-absent"},
			"could not re-verify pane ownership for session s3",
		},
	}
	for name, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := writelease.VerifyPaneOwnership(ctx, tc.id)
		cancel()
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
	}
}

// BUG-031: content and Enter must never share one SendKeys write.
func TestWriteLeasePackage_NoDirectSendKeysPlusEnterConcatenation(t *testing.T) {
	t.Parallel()
	sendkeysguard.CheckNoSingleWriteEnterConcatenation(t, ".")
}

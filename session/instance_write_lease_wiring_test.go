package session

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// T-WL-11
func TestTerminalWriteLeaseFlag_ShouldSerializeWhenOnAndReturnANonExclusiveLeaseWhenOffAndFailClosedOnAnUnreadableConfig(t *testing.T) {
	t.Parallel()
	var nilFlag *writelease.LeaseFlag
	assert.True(t, nilFlag.Enabled(), "an unreadable config (no flag value) keeps the lease on")
	assert.True(t, (&writelease.LeaseFlag{}).Enabled(), "default on")

	flag := &writelease.LeaseFlag{}
	inst := instance.NewWithData(fields.Data{Title: "flag", UUID: fixturetest.FakeLeaseOwner})
	inst.SetLeaseFlag(flag)

	a, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterSteer)
	require.True(t, ok)
	_, ok = inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
	assert.False(t, ok, "on: exclusive")
	a.Release()

	flag.SetEnabled(false)
	b, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterSteer)
	require.True(t, ok)
	c, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
	require.True(t, ok, "off: non-exclusive, today's behavior")
	d, err := inst.AcquireTerminalWriteLease(context.Background(), writelease.LeaseWriterMCP, 0)
	require.NoError(t, err)

	// The capability types keep working with the flag off; a zero value is still refused.
	pane := fixturetest.NewFakePaneSubmitter()
	pane.Updates = []bool{true}
	require.ErrorIs(t, writelease.SubmitDriverContent(context.Background(), pane, &writelease.HeldLease{}, "x", time.Millisecond, time.Millisecond), writelease.ErrNoLease)
	require.NoError(t, writelease.SendKeysWithTimeout(context.Background(), pane, b, "x", time.Second))
	c.Release()
	d.Release()

	flag.SetEnabled(true)
	writelease.AssertLeaseFree(t, inst)
	e, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterSteer)
	require.True(t, ok)
	_, ok = inst.TryTerminalWriteLease(writelease.LeaseWriterMCP)
	assert.False(t, ok, "back on: exclusive again")
	e.Release()
}

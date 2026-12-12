package peertrust

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/hostclaim"
)

type flags struct{ move, write bool }

func (f flags) SessionMoveEnabled() bool      { return f.move }
func (f flags) PeerWriteChannelEnabled() bool { return f.write }

func hid(t *testing.T, s string) hostclaim.HostID {
	t.Helper()
	id, err := hostclaim.ParseHostID(s)
	require.NoError(t, err)
	return id
}

func TestGate_should_DenyUntrusted_When_PeerPending(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostEnemy, keyFor(2), "pin")
	g := NewGate(s, flags{true, true})

	ok, reason := g.AllowAcceptFrom(hid(t, hostEnemy))

	assert.False(t, ok)
	assert.Equal(t, hostclaim.ReasonUntrusted, reason)
}

func TestGate_should_DenyUntrusted_When_PeerUnknownOrRevoked(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin")
	_, err := s.ApprovePeer(hostTGT, DirectionBoth, t0)
	require.NoError(t, err)
	_, err = s.Revoke(hostTGT, t0)
	require.NoError(t, err)
	g := NewGate(s, flags{true, true})

	ok, reason := g.AllowAcceptFrom(hid(t, hostTGT))
	assert.False(t, ok)
	assert.Equal(t, hostclaim.ReasonUntrusted, reason)
	ok, reason = g.AllowAcceptFrom(hid(t, hostEnemy))
	assert.False(t, ok)
	assert.Equal(t, hostclaim.ReasonUntrusted, reason)
}

func TestGate_should_ReportDirection_When_OnlyMoveToPeerApproved(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin")
	_, err := s.ApprovePeer(hostTGT, DirectionSend, t0)
	require.NoError(t, err)
	g := NewGate(s, flags{true, true})

	okIn, reason := g.AllowAcceptFrom(hid(t, hostTGT))
	okOut, _ := g.AllowMoveTo(hid(t, hostTGT))

	assert.False(t, okIn)
	assert.Equal(t, hostclaim.ReasonDirection, reason)
	assert.True(t, okOut)
}

func TestGate_should_AllowBothWays_When_PairedBothDirections(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin"}, t0)
	require.NoError(t, err)
	g := NewGate(s, flags{true, true})

	okIn, _ := g.AllowAcceptFrom(hid(t, hostTGT))
	okOut, _ := g.AllowMoveTo(hid(t, hostTGT))

	assert.True(t, okIn)
	assert.True(t, okOut)
}

func TestGate_should_Deny_When_IdentityChangedSinceApproval(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin"}, t0)
	require.NoError(t, err)
	_, err = s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "rotated"}, t0)
	require.NoError(t, err)
	g := NewGate(s, flags{true, true})

	okIn, reason := g.AllowAcceptFrom(hid(t, hostTGT))
	okOut, _ := g.AllowMoveTo(hid(t, hostTGT))

	assert.False(t, okIn)
	assert.Equal(t, hostclaim.ReasonUntrusted, reason)
	assert.False(t, okOut, "moves to a peer whose identity changed are blocked")
}

func TestGate_should_Deny_When_FlagOff(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin"}, t0)
	require.NoError(t, err)

	for _, f := range []flags{{false, true}, {true, false}, {false, false}} {
		g := NewGate(s, f)
		okIn, _ := g.AllowAcceptFrom(hid(t, hostTGT))
		okOut, _ := g.AllowMoveTo(hid(t, hostTGT))
		assert.False(t, okIn, "%+v", f)
		assert.False(t, okOut, "%+v", f)
	}
}

func TestGate_should_FailClosed_When_NoFlagReader(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin"}, t0)
	require.NoError(t, err)

	ok, _ := NewGate(s, nil).AllowAcceptFrom(hid(t, hostTGT))

	assert.False(t, ok)
}

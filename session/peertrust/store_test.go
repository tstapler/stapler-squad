package peertrust

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/hostclaim"
)

const (
	hostTGT   = "host_01BX5ZZKBKACTAV9WEVGEMMVRZ"
	hostEnemy = "host_01CZ7YJ5K9QFQ3N3N3N3N3N3N3"
)

var t0 = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

func keyFor(seed byte) ed25519.PublicKey {
	s := make([]byte, ed25519.SeedSize)
	for i := range s {
		s[i] = seed + byte(i)
	}
	return ed25519.NewKeyFromSeed(s).Public().(ed25519.PublicKey)
}

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	return s
}

func observe(t *testing.T, s *Store, id string, key ed25519.PublicKey, pin string) PeerTrust {
	t.Helper()
	p, err := s.Observe(ObserveInput{HostID: id, PublicKey: key, TLSPin: pin, DisplayName: "peer"}, t0)
	require.NoError(t, err)
	return p
}

func TestObserve_should_EnrolPending_When_HostFirstSeen(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	p := observe(t, s, hostTGT, keyFor(1), "pin1")

	assert.Equal(t, StatePending, p.State)
	assert.False(t, p.MayMoveToPeer)
	assert.False(t, p.MayAcceptFromPeer)
}

func TestObserve_should_NotChangeTrust_When_ApprovedPeerReadvertises(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")
	_, err := s.ApprovePeer(hostTGT, DirectionBoth, t0.Add(time.Minute))
	require.NoError(t, err)

	later := t0.Add(time.Hour)
	p, err := s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin1", DisplayName: "renamed"}, later)

	require.NoError(t, err)
	assert.Equal(t, StateApproved, p.State)
	assert.True(t, p.MayAcceptFromPeer)
	assert.True(t, p.ApprovedAt.Equal(t0.Add(time.Minute)), "ApprovedAt is unchanged")
	assert.True(t, p.LastSeenAt.Equal(later))
}

func TestObserve_should_FlagIdentityChanged_When_PinDiffersFromApprovedPin(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")
	_, err := s.ApprovePeer(hostTGT, DirectionBoth, t0)
	require.NoError(t, err)

	p, err := s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin-other"}, t0.Add(time.Minute))

	require.NoError(t, err)
	assert.True(t, p.IdentityChanged)
	assert.Equal(t, StateApproved, p.State, "the state itself is untouched; the gate blocks on IdentityChanged")
}

func TestObserve_should_FlagIdentityChanged_When_KeyDiffersFromPinned(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")

	p, err := s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(2), TLSPin: "pin1"}, t0)

	require.NoError(t, err)
	assert.True(t, p.IdentityChanged)
	assert.Equal(t, Fingerprint(FingerprintOf(keyFor(1))), p.Fingerprint(), "the pinned key is never replaced")
}

func TestStore_should_SeeAnotherHandlesEdits_When_FileChangedBetweenReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	server, err := NewStore(dir)
	require.NoError(t, err)
	cli, err := NewStore(dir)
	require.NoError(t, err)
	observe(t, server, hostTGT, keyFor(1), "pin1")

	_, err = cli.ApprovePeer(hostTGT, DirectionBoth, t0)
	require.NoError(t, err)

	p, ok, err := server.Get(hostTGT)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, StateApproved, p.State, "the gate rereads the file on each check")
}

func TestStore_should_WriteOwnerOnlyFile_When_Persisting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := NewStore(dir)
	require.NoError(t, err)
	observe(t, s, hostTGT, keyFor(1), "pin1")

	info, err := os.Stat(filepath.Join(dir, "peer_trust.json"))

	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestRevoke_should_ClearBothDirections(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")
	_, err := s.ApprovePeer(hostTGT, DirectionBoth, t0)
	require.NoError(t, err)

	p, err := s.Revoke(hostTGT, t0.Add(time.Minute))

	require.NoError(t, err)
	assert.Equal(t, StateRevoked, p.State)
	assert.False(t, p.MayMoveToPeer)
	assert.False(t, p.MayAcceptFromPeer)
}

func TestApprovePeer_should_ReturnNotFound_When_HostUnknown(t *testing.T) {
	t.Parallel()
	_, err := newStore(t).ApprovePeer(hostTGT, DirectionBoth, t0)

	require.ErrorIs(t, err, ErrUnknownPeer)
}

func TestApprovePeer_should_HonourDirection(t *testing.T) {
	t.Parallel()
	for dir, want := range map[Direction][2]bool{
		DirectionSend:    {true, false},
		DirectionReceive: {false, true},
		DirectionBoth:    {true, true},
	} {
		s := newStore(t)
		observe(t, s, hostTGT, keyFor(1), "pin1")

		p, err := s.ApprovePeer(hostTGT, dir, t0)

		require.NoError(t, err)
		assert.Equal(t, want[0], p.MayMoveToPeer, dir)
		assert.Equal(t, want[1], p.MayAcceptFromPeer, dir)
	}
}

func TestApproveWithTypedFingerprint_should_Approve_When_TypedMatches(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")
	typed := FingerprintOf(keyFor(1)).Display()

	p, err := s.ApproveWithTypedFingerprint(hostTGT, typed, DirectionBoth, t0)

	require.NoError(t, err)
	assert.Equal(t, StateApproved, p.State)
}

func TestApproveWithTypedFingerprint_should_AcceptLowercaseUnspaced_When_SameDigits(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")

	_, err := s.ApproveWithTypedFingerprint(hostTGT, FingerprintOf(keyFor(1)).Hex(), DirectionBoth, t0)

	require.NoError(t, err)
}

func TestApprove_should_RejectMismatchedFingerprint_When_KeyGroundToCollidingPrefix(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	real := FingerprintOf(keyFor(1)) // printed on the real workspace console
	var ground Fingerprint           // the attacker's key: first 12 bytes (24 hex digits) equal the real one
	copy(ground[:12], real[:12])
	for i := 12; i < 32; i++ {
		ground[i] = 0xEE
	}
	s.fingerprintOf = func(key ed25519.PublicKey) Fingerprint {
		if string(key) == string(keyFor(2)) {
			return ground
		}
		return FingerprintOf(key)
	}
	var denied []string
	s.OnApprovalDenied = func(reason string) { denied = append(denied, reason) }
	observe(t, s, hostEnemy, keyFor(2), "enemy-pin")

	_, err := s.ApproveWithTypedFingerprint(hostEnemy, real.Display(), DirectionBoth, t0)

	require.ErrorIs(t, err, ErrFingerprintMismatch)
	p, _, _ := s.Get(hostEnemy)
	assert.Equal(t, StatePending, p.State)
	assert.Equal(t, []string{"fingerprint_mismatch"}, denied)
}

func TestApproveWithTypedFingerprint_should_RejectMalformedInput(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")

	for _, typed := range []string{"", "abcd", "zz" + FingerprintOf(keyFor(1)).Hex()[2:]} {
		_, err := s.ApproveWithTypedFingerprint(hostTGT, typed, DirectionBoth, t0)
		require.ErrorIs(t, err, ErrFingerprintMismatch, typed)
	}
}

func TestApprovePaired_should_ApproveBothDirections_AndRecordPin(t *testing.T) {
	t.Parallel()
	s := newStore(t)

	p, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin1", DisplayName: "ws"}, t0)

	require.NoError(t, err)
	assert.Equal(t, StateApproved, p.State)
	assert.True(t, p.MayMoveToPeer)
	assert.True(t, p.MayAcceptFromPeer)
	assert.Equal(t, "pin1", p.ApprovedPin)
}

func TestApprovePaired_should_KeepTheApprovedPin_When_TheSenderPresentsNoPin(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pin1"}, t0)
	require.NoError(t, err)

	// The CLI half of a pairing has no TLS listener, so the host it pairs to sees an empty pin.
	p, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1)}, t0)

	require.NoError(t, err)
	assert.Equal(t, "pin1", p.ApprovedPin)
	assert.Equal(t, StateApproved, p.State)
}

func TestApprovePaired_should_Refuse_When_HostAlreadyPinnedToAnotherKey(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	observe(t, s, hostTGT, keyFor(1), "pin1")

	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(2), TLSPin: "pin1"}, t0)

	require.ErrorIs(t, err, ErrKeyConflict)
}

var _ hostclaim.TrustGate = (*Gate)(nil)

func TestApprovePaired_should_NotApproveAnObservedPin_When_TheSenderPresentsNoPin(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "observed"}, t0)
	require.NoError(t, err)

	p, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1)}, t0)

	require.NoError(t, err)
	assert.Empty(t, p.ApprovedPin, "a pairing that vouched for no pin approves none")
}

func TestApprovePaired_should_KeepTheApprovedPinAndTheMismatchFlag_When_AnObservedPinConflictsAndTheSenderPresentsNone(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	_, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pinA"}, t0)
	require.NoError(t, err)
	_, err = s.Observe(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1), TLSPin: "pinB"}, t0)
	require.NoError(t, err)

	p, err := s.ApprovePaired(ObserveInput{HostID: hostTGT, PublicKey: keyFor(1)}, t0)

	require.NoError(t, err)
	assert.Equal(t, "pinA", p.ApprovedPin)
	assert.True(t, p.IdentityChanged, "a pairing that vouched for no pin does not resolve the conflict")
}

package sshremote

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// trustHarness is a cost harness whose prober consults a known-hosts file the way the server does:
// the check re-reads the file on every tick through its own store, while the test writes through a
// second store over the same file, standing in for `remote trust` running in another process.
type trustHarness struct {
	*costHarness
	identity string
	proberSt *KnownHostsStore // the prober's view of the file
	cliSt    *KnownHostsStore // what another process writes through
}

func newTrustHarness(t *testing.T, tr *costTransport) *trustHarness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssh_known_hosts")
	proberSt, err := NewKnownHostsStore(withKnownHostsPath(path))
	require.NoError(t, err)
	cliSt, err := NewKnownHostsStore(withKnownHostsPath(path))
	require.NoError(t, err)
	identity := remotespec.HostKeyIdentity(remotespec.KindStdio, "dev-1")
	policy := DefaultWrapperCostPolicy()
	h := newCostHarness(t, &policy, tr, WithTrustCheck(func() (bool, error) { return proberSt.IsHostTrusted(identity) }))
	return &trustHarness{costHarness: h, identity: identity, proberSt: proberSt, cliSt: cliSt}
}

func (h *trustHarness) tick(n int) {
	h.t.Helper()
	for i := 0; i < n; i++ {
		h.advance(time.Minute)
	}
}

func TestProber_should_StartWrapperZeroTimesAndReportNeedsTrust_When_StdioHasNoKnownHostsEntry(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{})

	h.tick(10)

	assert.Empty(t, h.tr.starts(), "no wrapper start while the remote needs trust")
	assert.EqualValues(t, 0, h.hooked.Load(), "the process-start hook never fires either")
	assert.Equal(t, RemoteConnectionStateNeedsTrust, h.prober.State())
	assert.ErrorIs(t, h.prober.LastProbeError(), ErrNeedsTrust)

	require.NoError(t, h.cliSt.Trust(h.identity, newTestHostKey(t)))
	h.tick(1)

	assert.Len(t, h.tr.starts(), 1, "the next tick dials exactly once after the entry appears")
	assert.Equal(t, RemoteConnectionStateConnected, h.prober.State())
	assert.NoError(t, h.prober.LastProbeError())
}

func TestProber_should_NotSpendHourlyStartCap_When_RemoteNeedsTrustForHours(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{})

	h.tick(180) // three hours of ticks, far past the 20 starts/hour cap if they counted
	require.Empty(t, h.tr.starts())
	require.NoError(t, h.cliSt.Trust(h.identity, newTestHostKey(t)))
	h.tick(1)

	assert.Len(t, h.tr.starts(), 1)
	assert.Equal(t, RemoteConnectionStateConnected, h.prober.State(), "not Disconnected with a cap-reached cause")
}

func TestProber_should_ReturnToNeedsTrust_When_TargetOrCommandEdited(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{})
	require.NoError(t, h.cliSt.Trust(h.identity, newTestHostKey(t)))
	h.tick(1)
	require.Equal(t, RemoteConnectionStateConnected, h.prober.State())
	startsBefore := len(h.tr.starts())

	// UpdateRemote changing target or command clears the entry; the prober sees it on its next tick.
	require.NoError(t, h.cliSt.Forget(h.identity))
	h.tick(3)

	assert.Equal(t, RemoteConnectionStateNeedsTrust, h.prober.State(), "needs trust, not a key-mismatch failure")
	assert.Len(t, h.tr.starts(), startsBefore, "no wrapper start after trust was cleared")
	assert.ErrorIs(t, h.prober.LastProbeError(), ErrNeedsTrust)

	// Re-trust with a rotated key: the old entry is replaced, and the prober connects again.
	require.NoError(t, h.cliSt.Trust(h.identity, newTestHostKey(t)))
	h.tick(1)
	assert.Equal(t, RemoteConnectionStateConnected, h.prober.State())
}

func TestProber_should_StillSpawn_When_ExplicitProbeRunsWhileNeedsTrust(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{})
	h.tick(2)
	require.Empty(t, h.tr.starts())

	err := h.prober.ProbeNow(context.Background())

	require.NoError(t, err)
	assert.Len(t, h.tr.starts(), 1, "an explicit Test is exempt from the needs-trust gate")
	assert.EqualValues(t, 1, h.hooked.Load())
}

func TestProber_should_LeaveNeedsTrust_When_TrustedButDialFails(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{failFor: -1})
	h.tick(1)
	require.Equal(t, RemoteConnectionStateNeedsTrust, h.prober.State())
	require.NoError(t, h.cliSt.Trust(h.identity, newTestHostKey(t)))

	h.tick(1)

	assert.Len(t, h.tr.starts(), 1)
	assert.Equal(t, RemoteConnectionStateDisconnected, h.prober.State(), "a dial failure after trust is a connectivity problem")
}

func TestProber_should_StayNeedsTrust_When_ExplicitProbeFailsOnUntrustedRemote(t *testing.T) {
	t.Parallel()
	h := newTrustHarness(t, &costTransport{failFor: -1})
	h.tick(1)

	require.Error(t, h.prober.ProbeNow(context.Background()))

	assert.Equal(t, RemoteConnectionStateNeedsTrust, h.prober.State())
}

func TestProber_should_TreatCheckErrorAsUntrusted_When_KnownHostsUnreadable(t *testing.T) {
	t.Parallel()
	policy := DefaultWrapperCostPolicy()
	h := newCostHarness(t, &policy, &costTransport{}, WithTrustCheck(func() (bool, error) { return true, errors.New("known_hosts unreadable") }))

	h.advance(5 * time.Minute)

	assert.Empty(t, h.tr.starts(), "fail closed: an unreadable store never spawns")
	assert.Equal(t, RemoteConnectionStateNeedsTrust, h.prober.State())
}

func TestKnownHostsStore_Forget_should_RemoveOnlyThatHost_When_EntriesExist(t *testing.T) {
	t.Parallel()
	s := newTestKnownHostsStore(t)
	a, b := remotespec.HostKeyIdentity(remotespec.KindStdio, "a"), remotespec.HostKeyIdentity(remotespec.KindStdio, "b")
	require.NoError(t, s.Trust(a, newTestHostKey(t)))
	require.NoError(t, s.Trust(b, newTestHostKey(t)))

	require.NoError(t, s.Forget(a))

	trustedA, err := s.IsHostTrusted(a)
	require.NoError(t, err)
	trustedB, err := s.IsHostTrusted(b)
	require.NoError(t, err)
	assert.False(t, trustedA)
	assert.True(t, trustedB)
	assert.NoError(t, s.Forget(a), "forgetting an absent host is a no-op")
}

func TestHostKeyIdentity_should_UseReservedInvalidNamespace_When_KindHasNoHost(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "[stdio.dev-1.invalid]:22", remotespec.HostKeyIdentity(remotespec.KindStdio, "dev-1"))
}

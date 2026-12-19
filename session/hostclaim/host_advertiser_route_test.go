package hostclaim

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A peer reached only through a tunnel (peer_routes.json) is unreachable at its advertised
// address, so without a route-aware dial its registry entry is never refreshed and expires.
func TestHostAdvertiser_BroadcastOnce_should_RefreshAPeer_When_ADialerReachesItThroughATunnel(t *testing.T) {
	t.Parallel()
	self := fixedIdentity(t, srcHostID, 0)
	peer := fixedIdentity(t, tgtHostID, 1)
	peerAddr := []string{"peer.example:8444"}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(newTestAdvertisement(t, peer, peerAddr, time.Now()))
	}))
	t.Cleanup(srv.Close)

	clock := &fakeClock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	reg, err := NewHostRegistryWithClock(t.TempDir(), 15*time.Minute, clock)
	require.NoError(t, err)
	_, _, err = reg.Advertise(newTestAdvertisement(t, peer, peerAddr, clock.now))
	require.NoError(t, err)
	clock.Advance(10 * time.Minute)

	adv := NewHostAdvertiser(self, reg, []string{"self.example:8444"}, time.Hour)
	adv.SetDialerFor(func(id HostID) DialFunc {
		if id != peer.ID {
			return nil
		}
		return func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		}
	})

	adv.BroadcastOnce(context.Background())

	entry, ok := reg.Lookup(peer.ID)
	require.True(t, ok)
	assert.Equal(t, clock.now, entry.LastSeenAt, "the tunnelled advertisement refreshed the entry")
}

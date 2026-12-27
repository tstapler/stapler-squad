package hostclaim

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pipeListener hands in-memory connections to an http server so the whole exchange stays
// inside a synctest bubble (a real socket would not advance the fake clock).
type pipeListener struct {
	conns chan net.Conn
	once  sync.Once
	done  chan struct{}
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, errors.New("listener closed")
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func (l *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Runs the advertiser's refresh loop past the full registry TTL: a peer reachable only
// through a tunnel must stay registered when a route dialer exists, and expire without one.
func TestHostAdvertiser_Run_should_KeepATunnelledPeerPastTheRegistryTTL_When_ARouteDialerIsSet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		withDialer bool
		wantLive   bool
	}{
		{"with a route dialer the entry survives 20 minutes", true, true},
		{"without a route dialer the entry expires", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				self := fixedIdentity(t, srcHostID, 0)
				peer := fixedIdentity(t, tgtHostID, 1)
				peerAddr := []string{"peer.example:8444"}

				ln := newPipeListener()
				srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_ = json.NewEncoder(w).Encode(newTestAdvertisement(t, peer, peerAddr, time.Now()))
				}))
				srv.Listener = ln
				srv.StartTLS()
				defer srv.Close()

				reg, err := NewHostRegistry(t.TempDir(), 15*time.Minute)
				require.NoError(t, err)
				_, _, err = reg.Advertise(newTestAdvertisement(t, peer, peerAddr, time.Now()))
				require.NoError(t, err)

				adv := NewHostAdvertiser(self, reg, []string{"self.example:8444"}, 5*time.Minute)
				adv.client.Transport = &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
					return nil, errors.New("peer is not directly reachable")
				}}
				if tc.withDialer {
					adv.SetDialerFor(func(id HostID) DialFunc {
						if id == peer.ID {
							return ln.dial
						}
						return nil
					})
				}
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() { defer close(done); adv.Run(ctx) }()

				time.Sleep(20 * time.Minute) //nolint:notimesleeptest virtual time inside a synctest bubble
				require.NoError(t, reg.Prune())
				_, live := reg.Lookup(peer.ID)
				assert.Equal(t, tc.wantLive, live)

				cancel()
				<-done
			})
		})
	}
}

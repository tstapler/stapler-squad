package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/tlscert"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/movestore"
	"github.com/tstapler/stapler-squad/session/peertrust"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type moveFlagsFake struct{ on bool }

func (f moveFlagsFake) SessionMoveEnabled() bool      { return f.on }
func (f moveFlagsFake) PeerWriteChannelEnabled() bool { return f.on }

func newMoveRoutes(t *testing.T, on bool) (*http.ServeMux, *sessionmove.Service) {
	t.Helper()
	dir := t.TempDir()
	identity, err := hostclaim.LoadOrCreateHostIdentity(dir)
	require.NoError(t, err)
	reg, err := hostclaim.NewHostRegistry(dir, time.Hour)
	require.NoError(t, err)
	repo := session.NewTestEntRepository(t)
	mux := http.NewServeMux()
	svc, err := RegisterSessionMove(mux, SessionMoveConfig{
		ConfigDir: dir, Identity: identity, Registry: reg,
		Moves:   movestore.New(repo.Client, movestore.Ports{}),
		Session: newMoveSessionPort(liveMoveSource{}, liveMoveTarget{}),
		Flags:   moveFlagsFake{on: on},
	})
	require.NoError(t, err)
	return mux, svc
}

func TestRegisterSessionMove_should_Answer404ToEveryone_When_FlagsOff(t *testing.T) {
	t.Parallel()
	mux, svc := newMoveRoutes(t, false)
	assert.False(t, svc.Enabled())
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, sessionmove.PathPrepare, strings.NewReader("{}")))
	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestRegisterSessionMove_should_RejectUnsignedRequest_When_FlagsOn(t *testing.T) {
	t.Parallel()
	mux, svc := newMoveRoutes(t, true)
	assert.True(t, svc.Enabled())
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, sessionmove.PathPrepare, strings.NewReader("{}")))
	assert.NotEqual(t, http.StatusNotFound, rr.Code, "the route is live")
	assert.GreaterOrEqual(t, rr.Code, 400)
	assert.NotEqual(t, http.StatusOK, rr.Code)
}

func resolverFor(t *testing.T) registryEndpointResolver {
	t.Helper()
	dir := t.TempDir()
	reg, err := hostclaim.NewHostRegistry(dir, time.Hour)
	require.NoError(t, err)
	idDir := t.TempDir()
	peer, err := hostclaim.LoadOrCreateHostIdentity(idDir)
	require.NoError(t, err)
	rec := hostclaim.BuildAdvertisement(peer, []string{"203.0.113.9:8444"}, time.Now())
	_, accepted, err := reg.Advertise(rec)
	require.NoError(t, err)
	require.True(t, accepted)
	return registryEndpointResolver{Registry: reg}
}

func TestPinnedTLSConfig_should_AcceptOnlyTheMatchingLeafKey(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(srv.Close)
	cert := srv.TLS.Certificates[0]
	pin, err := tlscert.LeafSPKIPin(cert)
	require.NoError(t, err)

	get := func(cfgPin string) error {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: pinnedTLSConfig(cfgPin)}}
		resp, err := c.Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	assert.NoError(t, get(pin), "matching pin connects despite the self-signed chain")
	assert.Error(t, get(strings.Repeat("0", 64)), "a different key must be refused")
	assert.Error(t, get(""), "an empty pin must never match")
}

func TestRegistryEndpointResolver_should_FailClosed_When_PeerHasNoPin(t *testing.T) {
	t.Parallel()
	r := resolverFor(t)
	var only movespec.HostID
	for _, e := range r.Registry.Snapshot() {
		only = movespec.HostID(e.HostID.String())
	}
	require.NotEmpty(t, only)
	_, err := r.resolve(context.Background(), only)
	assert.ErrorIs(t, err, errMovePeerPinMissing)
	_, err = r.resolve(context.Background(), "0123456789abcdef0123456789abcdef")
	assert.Error(t, err)
}

func TestRegistryEndpointResolver_should_DialThroughRoute_When_HostWasPairedViaTunnel(t *testing.T) {
	t.Parallel()
	reg, err := hostclaim.NewHostRegistry(t.TempDir(), time.Hour)
	require.NoError(t, err)
	peer, err := hostclaim.LoadOrCreateHostIdentity(t.TempDir())
	require.NoError(t, err)
	_, accepted, err := reg.Advertise(hostclaim.BuildAdvertisementWithPin(peer, []string{"203.0.113.9:8444"}, time.Now(), strings.Repeat("a", 64)))
	require.NoError(t, err)
	require.True(t, accepted)
	var asked string
	r := registryEndpointResolver{Registry: reg, Route: func(id string) ([]string, bool) {
		asked = id
		return []string{"/nonexistent-tunnel-cmd"}, true
	}}
	ep, err := r.resolve(context.Background(), movespec.HostID(peer.ID.String()))
	require.NoError(t, err)
	_, err = ep.HTTP.Get(ep.BaseURL) //nolint:noctx,bodyclose // test
	require.Error(t, err)
	assert.Contains(t, err.Error(), "peertunnel", "the dial must go through the tunnel command, not TCP")
	assert.Equal(t, peer.ID.String(), asked)
}

func TestRegistryEndpointResolver_should_UseTheApprovedPin_When_PairedButNeverAdvertisedOne(t *testing.T) {
	t.Parallel()
	r := resolverFor(t) // the registry entry carries no pin: the pairing flow never wrote one there
	var only movespec.HostID
	for _, e := range r.Registry.Snapshot() {
		only = movespec.HostID(e.HostID.String())
	}
	require.NotEmpty(t, only)
	trust, err := peertrust.NewStore(t.TempDir())
	require.NoError(t, err)
	r.Trust = trust
	_, err = r.resolve(context.Background(), only)
	require.ErrorIs(t, err, errMovePeerPinMissing, "before pairing there is no pin")

	entry, _ := r.Registry.Lookup(mustHostID(t, only))
	_, err = trust.ApprovePaired(peertrust.ObserveInput{HostID: string(only), PublicKey: entry.PublicKey, TLSPin: strings.Repeat("b", 64)}, time.Now())
	require.NoError(t, err)

	ep, err := r.resolve(context.Background(), only)
	require.NoError(t, err, "a successful pairing must be enough to resolve the peer")
	assert.NotNil(t, ep.HTTP)
}

func TestRegistryEndpointResolver_should_NotUseAPin_When_ApprovalWasRevoked(t *testing.T) {
	t.Parallel()
	r := resolverFor(t)
	var only movespec.HostID
	for _, e := range r.Registry.Snapshot() {
		only = movespec.HostID(e.HostID.String())
	}
	trust, err := peertrust.NewStore(t.TempDir())
	require.NoError(t, err)
	r.Trust = trust
	entry, _ := r.Registry.Lookup(mustHostID(t, only))
	_, err = trust.ApprovePaired(peertrust.ObserveInput{HostID: string(only), PublicKey: entry.PublicKey, TLSPin: strings.Repeat("b", 64)}, time.Now())
	require.NoError(t, err)
	_, err = trust.Revoke(string(only), time.Now())
	require.NoError(t, err)

	_, err = r.resolve(context.Background(), only)
	assert.ErrorIs(t, err, errMovePeerPinMissing)
}

func mustHostID(t *testing.T, id movespec.HostID) hostclaim.HostID {
	t.Helper()
	h, err := hostclaim.ParseHostID(string(id))
	require.NoError(t, err)
	return h
}

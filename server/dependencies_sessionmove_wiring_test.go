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

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/hostclaim"
)

type pairFlag struct{ on bool }

func (f *pairFlag) PeerWriteChannelEnabled() bool { return f.on }

func pairingMux(t *testing.T, flags *pairFlag) *http.ServeMux {
	t.Helper()
	dir := t.TempDir()
	id, err := hostclaim.LoadOrCreateHostIdentity(dir)
	require.NoError(t, err)
	reg, err := hostclaim.NewHostRegistry(dir, time.Hour)
	require.NoError(t, err)
	mux := http.NewServeMux()
	require.NoError(t, RegisterPeerPairing(mux, PeerPairingConfig{ConfigDir: dir, Identity: id, Registry: reg, Flags: flags}))
	return mux
}

func TestRegisterPeerPairing_should_Answer404ToEveryCaller_When_PeerWriteChannelIsOff(t *testing.T) {
	t.Parallel()
	flags := &pairFlag{on: false}
	mux := pairingMux(t, flags)

	off := httptest.NewRecorder()
	mux.ServeHTTP(off, httptest.NewRequest(http.MethodPost, hostclaim.PeerPairPath, strings.NewReader(`{}`)))
	assert.Equal(t, http.StatusNotFound, off.Code)

	flags.on = true
	on := httptest.NewRecorder()
	mux.ServeHTTP(on, httptest.NewRequest(http.MethodPost, hostclaim.PeerPairPath, strings.NewReader(`{}`)))
	assert.NotEqual(t, http.StatusNotFound, on.Code, "with the flag on the route exists and rejects the unsigned request itself")
	assert.Equal(t, http.StatusUpgradeRequired, on.Code, "an unsigned (v1) request to a v2-only path is refused")
}

type fakeMovedTo struct {
	host  movespec.HostID
	moved bool
}

func (f fakeMovedTo) MovedTo(context.Context, string) (movespec.HostID, bool, error) {
	return f.host, f.moved, nil
}

func TestMoveTombstoneAdapter_should_ReportDestinationHostAsString(t *testing.T) {
	t.Parallel()
	host, moved, err := moveTombstoneAdapter{src: fakeMovedTo{host: "host_X", moved: true}}.MovedTo(context.Background(), "u")
	require.NoError(t, err)
	assert.True(t, moved)
	assert.Equal(t, "host_X", host)
}

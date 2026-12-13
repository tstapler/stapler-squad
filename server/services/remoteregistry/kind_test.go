package remoteregistry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

func TestKindOf_should_ReadStoredKindAndDefaultToSSH_When_Empty(t *testing.T) {
	t.Parallel()
	assert.Equal(t, remotespec.KindSSH, KindOf(&config.RemoteConfig{}))
	assert.Equal(t, remotespec.KindCommand, KindOf(&config.RemoteConfig{Kind: "command"}))
	assert.Equal(t, remotespec.RemoteKind("telnet"), KindOf(&config.RemoteConfig{Kind: "telnet"}), "an unknown kind is not silently ssh")
}

func TestCheckEnabled_should_ReportFlagUnknownKindAndRow_When_Asked(t *testing.T) {
	t.Parallel()
	on := false
	r := NewRegistry(WithFlagEnabled(func(string) bool { return on }))

	_, err := r.CheckEnabled(remotespec.KindCommand)
	require.ErrorIs(t, err, ErrKindDisabled, "flag off")
	on = true
	caps, err := r.CheckEnabled(remotespec.KindCommand)
	require.NoError(t, err)
	assert.True(t, caps.CommandBearing, "works with no Factory registered")
	_, err = r.CheckEnabled(remotespec.KindSSH)
	require.NoError(t, err, "ssh is ungated")
	_, err = r.CheckEnabled("telnet")
	require.ErrorIs(t, err, ErrUnknownKind)
}

func TestTransportFor_should_RouteByStoredKind_When_RemoteHasKind(t *testing.T) {
	t.Parallel()
	r := NewRegistry(WithFlagEnabled(func(string) bool { return true }))
	cmd, direct := &fakeFactory{}, &fakeFactory{}
	require.NoError(t, r.Register(remotespec.KindCommand, cmd))
	require.NoError(t, r.Register(remotespec.KindSSH, direct))

	_, err := r.TransportFor(&config.RemoteConfig{Name: "a", Kind: "command"})
	require.NoError(t, err)
	_, err = r.TransportFor(&config.RemoteConfig{Name: "b"})
	require.NoError(t, err)

	assert.Len(t, cmd.transports(), 1)
	assert.Len(t, direct.transports(), 1)
}

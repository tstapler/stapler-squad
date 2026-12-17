package flagsvc

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
)

func TestFeatureFlags_should_DefaultBothSshCommandAndSshConfigFalse_When_FreshConfig(t *testing.T) {
	t.Parallel()
	reg := testFlagRegistry()
	fresh := &config.Config{}
	for _, name := range []string{featureflags.SSHCommandRemotesFlagName, featureflags.SSHConfigRemotesFlagName} {
		_, known := reg.Lookup(name)
		require.True(t, known, "%s must be registered", name)
		require.False(t, reg.Default(name), name)
		require.False(t, reg.Enabled(fresh, name), name)
	}
}

func TestUpdateFeatureFlag_should_ReturnPermissionDenied_When_TargetIsCommandOrConfigFlag(t *testing.T) {
	t.Parallel()
	svc := NewFeatureFlagServiceWithRegistry(testFlagRegistry())
	for _, name := range []string{featureflags.SSHCommandRemotesFlagName, featureflags.SSHConfigRemotesFlagName} {
		for _, enabled := range []bool{true, false} {
			err := flagUpdate(svc, name, enabled)
			require.Error(t, err)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%s enabled=%v", name, enabled)
		}
	}
}

func TestMoveFlags_should_BeConfigOnlyAndDefaultOff_When_Registered(t *testing.T) {
	t.Parallel()
	reg := testFlagRegistry()
	svc := NewFeatureFlagServiceWithRegistry(reg)
	for _, name := range []string{featureflags.SessionMoveFlagName, featureflags.PeerWriteChannelFlagName} {
		_, known := reg.Lookup(name)
		require.True(t, known, "%s must be registered", name)
		require.False(t, reg.Enabled(&config.Config{}, name), name)
		for _, enabled := range []bool{true, false} {
			err := flagUpdate(svc, name, enabled)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%s enabled=%v", name, enabled)
		}
	}
}

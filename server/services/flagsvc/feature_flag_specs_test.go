package flagsvc

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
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

var reviewQueueFlagNames = []string{featureflags.ReviewQueueDenseLayoutFlagName, featureflags.ReviewQueuePrefetchFlagName, featureflags.ReviewQueueSnapshotFirstFlagName}

func TestFeatureFlagSpecs_should_ListThreeReviewQueueFlagsDefaultOff_When_Registered(t *testing.T) {
	t.Parallel()
	reg := testFlagRegistry()
	for _, name := range reviewQueueFlagNames {
		spec, known := reg.Lookup(name)
		require.True(t, known, "%s must be registered", name)
		require.False(t, spec.ConfigOnly, "%s must be live-settable", name)
		require.False(t, reg.Default(name), name)
		if name == featureflags.ReviewQueueSnapshotFirstFlagName {
			require.Contains(t, spec.Description, "Deprecated no-op (ADR-042)")
			continue
		}
		require.Contains(t, spec.Description, "Read by the web client; applies on next page load")
	}
}

func TestFeatureFlagSpecs_should_RejectDuplicateKey_When_SpecRegisteredTwice(t *testing.T) {
	t.Parallel()
	specs := CoreFlagSpecs()
	dup := specs[0]
	dup.Name = reviewQueueFlagNames[0]
	require.Panics(t, func() { featureflags.NewRegistry(append(specs, dup)) })
}

func TestFeatureFlagService_should_ReturnLiveValue_When_FlagSetViaRpc(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	svc := NewFeatureFlagServiceWithRegistry(testFlagRegistry())
	for _, name := range reviewQueueFlagNames {
		require.NoError(t, flagUpdate(svc, name, true), name)
		resp, err := svc.GetFeatureFlags(context.Background(), connect.NewRequest(&sessionv1.GetFeatureFlagsRequest{}))
		require.NoError(t, err)
		var got *sessionv1.FeatureFlag
		for _, f := range resp.Msg.GetFlags() {
			if f.GetName() == name {
				got = f
			}
		}
		require.NotNil(t, got, name)
		require.True(t, got.GetEnabled(), name)
	}
}

package wsconn

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance"
)

func scrollParams(inst *instance.Instance, subscribers int) scrollbackRequestParams {
	return scrollbackRequestParams{
		writer:          testWriter(),
		instance:        inst,
		subscriberCount: subscribers,
		startLine:       "-100",
		endLine:         "-1",
		logPrefix:       "[test]",
		fallback:        func(string, string) (string, error) { return "tmux-native", nil },
	}
}

// With the flag at its default (on), every gate failure except UnsupportedPath
// silently answers from tmux capture-pane: no AppScroll (so no BLOCKED toast).
func TestScrollbackResultForRequest_should_FallBackSilentlyToTmux_When_DefaultOnGateFails(t *testing.T) {
	cases := []struct {
		name        string
		inst        func(t *testing.T) *instance.Instance
		subscribers int
		wantViewers bool
	}{
		{"NotAltScreen", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceForTest(t, "claude", false, detection.StatusIdle)
		}, 1, false},
		{"TooManyViewers", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceForTest(t, "claude", true, detection.StatusIdle)
		}, 2, true},
		{"ZeroSubscribersNoViewerNotice", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceForTest(t, "claude", true, detection.StatusIdle)
		}, 0, false},
		{"UnsafeStatus", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceForTest(t, "claude", true, detection.StatusProcessing)
		}, 1, false},
		{"NoActiveController", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceWithoutControllerForTest(t, "claude")
		}, 1, false},
		{"NoCapability", func(t *testing.T) *instance.Instance {
			return instance.NewScrollGateInstanceForTest(t, "bash", true, detection.StatusIdle)
		}, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svctest.WithIsolatedStateDir(t) // flag left unset: relies on the default-on registry value
			result, err := scrollbackResultForRequest(scrollParams(tc.inst(t), tc.subscribers))
			require.NoError(t, err)
			require.Nil(t, result.AppScroll, "gate failure must not produce an AppScrollbackResponse")
			require.Equal(t, "tmux-native", result.Content)
			require.Equal(t, tc.wantViewers, result.TooManyViewers)
		})
	}
}

func TestScrollbackResultForRequest_should_FallBackSilently_When_PathUnsupported(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	inst := instance.NewScrollGateInstanceForTest(t, "claude", true, detection.StatusIdle)
	result, err := scrollbackResultForRequest(scrollParams(inst, -1))
	require.NoError(t, err)
	require.Nil(t, result.AppScroll, "legacy per-connection path must not toast BLOCKED")
	require.False(t, result.TooManyViewers)
}

func TestScrollbackResultForRequest_should_UseTmux_When_FlagExplicitlyPersistedOff(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.TerminalAppScrollForwardingClaudeFlagName, false))
	inst := instance.NewScrollGateInstanceForTest(t, "claude", true, detection.StatusIdle)
	result, err := scrollbackResultForRequest(scrollParams(inst, -1))
	require.NoError(t, err)
	require.Nil(t, result.AppScroll)
	require.False(t, result.TooManyViewers)
}

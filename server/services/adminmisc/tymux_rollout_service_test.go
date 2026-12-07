package adminmisc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// newIsolatedTymuxRolloutService creates a TymuxRolloutService backed by a
// fresh temporary directory, preventing config state from leaking between
// tests (same isolation pattern as newIsolatedStreamHubRolloutService).
func newIsolatedTymuxRolloutService(t *testing.T) *TymuxRolloutService {
	t.Helper()
	svctest.WithIsolatedStateDir(t)
	s := NewTymuxRolloutService()
	// No real lsof/ss/exec probes in unit tests; version-specific tests override these.
	s.detectDaemon = func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo { return tymux.DaemonVersionInfo{} }
	s.replaceDaemon = func(context.Context, tymux.DaemonConfig, bool) (tymux.DaemonVersionInfo, error) {
		return tymux.DaemonVersionInfo{}, errors.New("replaceDaemon not stubbed")
	}
	s.checkBinary = func(string) error { return nil } // binary available by default
	return s
}

func withBinaryUnavailable(s *TymuxRolloutService) *TymuxRolloutService {
	s.checkBinary = func(string) error { return errors.New("tymuxd: not found") }
	return s
}

func boolPtr(b bool) *bool { return &b }

func TestSetTymuxGlobalOverride_BinaryUnavailable_EnableRefusedNotPersisted(t *testing.T) {
	s := withBinaryUnavailable(newIsolatedTymuxRolloutService(t))

	_, err := s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{ForceTymux: boolPtr(true)}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, set := config.LoadConfig().GetTymuxGlobalOverride()
	assert.False(t, set, "refused enable must not persist the flag")
}

func TestSetTymuxGlobalOverride_BinaryUnavailable_DisableAndClearAllowed(t *testing.T) {
	s := withBinaryUnavailable(newIsolatedTymuxRolloutService(t))

	for _, v := range []*bool{boolPtr(false), nil} {
		_, err := s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{ForceTymux: v}))
		require.NoError(t, err)
	}
}

func TestSetTymuxSessionOverride_BinaryUnavailable_EnableRefusedNotPersisted(t *testing.T) {
	s := withBinaryUnavailable(newIsolatedTymuxRolloutService(t))

	_, err := s.SetTymuxSessionOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxSessionOverrideRequest{SessionName: "canary", ForceTymux: boolPtr(true)}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Empty(t, config.LoadConfig().TymuxSessionOverrides, "refused enable must not persist the override")
}

func TestSetTymuxSessionOverride_BinaryUnavailable_ClearAndDisableAllowed(t *testing.T) {
	s := withBinaryUnavailable(newIsolatedTymuxRolloutService(t))

	for _, v := range []*bool{nil, boolPtr(false)} {
		_, err := s.SetTymuxSessionOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxSessionOverrideRequest{SessionName: "canary", ForceTymux: v}))
		require.NoError(t, err)
	}
}

func TestGetTymuxRolloutStatus_ReportsBinaryAvailable(t *testing.T) {
	for _, available := range []bool{true, false} {
		s := newIsolatedTymuxRolloutService(t)
		if !available {
			withBinaryUnavailable(s)
		}
		resp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
		require.NoError(t, err)
		assert.Equal(t, available, resp.Msg.GetBinaryAvailable())

		// Populated on mutating RPCs too, not just GetTymuxRolloutStatus.
		mut, err := s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{ForceTymux: boolPtr(false)}))
		require.NoError(t, err)
		assert.Equal(t, available, mut.Msg.GetBinaryAvailable())
	}
}

func TestCheckBinaryAvailable(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	require.NoError(t, err)
	dir := t.TempDir()
	nonExec := filepath.Join(dir, "tymuxd")
	require.NoError(t, os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o644))
	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"directory", dir, true},
		{"non-executable file", nonExec, true},
		{"bare name on PATH", "sh", false},
		{"absolute path (embed_tymux / TYMUXD_BIN)", exe, false},
		{"missing bare name", "tymuxd-does-not-exist-xyzzy", true},
		{"missing absolute path", "/nonexistent/dir/tymuxd", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkBinaryAvailable(tc.path)
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "embed_tymux")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestGetTymuxRolloutStatus_ReportsDaemonVersions(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)
	s.detectDaemon = func(context.Context, tymux.DaemonConfig) tymux.DaemonVersionInfo {
		return tymux.DaemonVersionInfo{Running: true, PID: 99, RunningVersion: "1.3.0", InstalledVersion: "1.2.0", Direction: tymux.VersionDowngrade}
	}

	resp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))

	require.NoError(t, err)
	d := resp.Msg.GetDaemon()
	assert.True(t, d.GetRunning())
	assert.Equal(t, int32(99), d.GetPid())
	assert.Equal(t, "1.3.0", d.GetRunningVersion())
	assert.Equal(t, "1.2.0", d.GetInstalledVersion())
	assert.Equal(t, sessionv1.TymuxdVersionDirection_TYMUXD_VERSION_DIRECTION_DOWNGRADE, d.GetDirection())
}

func TestReplaceTymuxd_MapsOutcomes(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantCode  connect.Code
		wantError bool
	}{
		{"ok", nil, 0, false},
		{"live sessions", fmt.Errorf("%w (2 live)", tymux.ErrLiveSessionsWouldBeInterrupted), connect.CodeFailedPrecondition, true},
		{"handoff refused", fmt.Errorf("%w: schema", tymux.ErrHandoffRefused), connect.CodeFailedPrecondition, true},
		{"handoff unavailable", tymux.ErrHandoffUnavailable, connect.CodeFailedPrecondition, true},
		{"handoff unverified", fmt.Errorf("%w: timeout", tymux.ErrHandoffVerifyFailed), connect.CodeAborted, true},
		{"other failure", errors.New("boom"), connect.CodeInternal, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newIsolatedTymuxRolloutService(t)
			var gotAllow bool
			s.replaceDaemon = func(_ context.Context, _ tymux.DaemonConfig, allow bool) (tymux.DaemonVersionInfo, error) {
				gotAllow = allow
				return tymux.DaemonVersionInfo{Running: true, RunningVersion: "1.3.0"}, tc.err
			}

			resp, err := s.ReplaceTymuxd(context.Background(), connect.NewRequest(&sessionv1.ReplaceTymuxdRequest{AllowInterruptLiveSessions: true}))

			assert.True(t, gotAllow, "the opt-in flag must reach the replace call")
			if tc.wantError {
				require.Error(t, err)
				assert.Equal(t, tc.wantCode, connect.CodeOf(err))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "1.3.0", resp.Msg.GetDaemon().GetRunningVersion())
		})
	}
}

// TestGetTymuxRolloutStatus_GlobalEnvVarAlwaysFalse is a regression guard:
// STAPLER_SQUAD_USE_TYMUX was removed in favor of the "tymux" feature flag
// (see GlobalOverride), so GlobalEnvVarSet must stay false even if that env
// var happens to be set in the environment.
func TestGetTymuxRolloutStatus_GlobalEnvVarAlwaysFalse(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)
	t.Setenv("STAPLER_SQUAD_USE_TYMUX", "true")

	resp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	//nolint:staticcheck // SA1019: intentionally reading the deprecated field — this test's whole point is asserting it's frozen false.
	assert.False(t, resp.Msg.GlobalEnvVarSet)
	assert.Nil(t, resp.Msg.RollbackRehearsalCompletedAt)
	assert.Empty(t, resp.Msg.SessionOverrides)
}

func TestGetTymuxRolloutStatus_ReportsRehearsalTimestamp(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)

	_, err := s.CompleteTymuxRollbackRehearsal(context.Background(), connect.NewRequest(&sessionv1.CompleteTymuxRollbackRehearsalRequest{}))
	require.NoError(t, err)
	resp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.RollbackRehearsalCompletedAt)
	assert.False(t, resp.Msg.RollbackRehearsalCompletedAt.AsTime().IsZero())
}

func TestSetTymuxGlobalOverride_SetsAndClears(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)
	forceFalse := false

	resp, err := s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{
		ForceTymux: &forceFalse,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.GlobalOverride)
	assert.False(t, *resp.Msg.GlobalOverride)

	// Unset ForceTymux clears the override (config.SetTymuxGlobalOverride's
	// nil-means-clear convention).
	resp, err = s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{}))
	require.NoError(t, err)
	assert.Nil(t, resp.Msg.GlobalOverride)
}

func TestGetTymuxRolloutStatus_ReportsGlobalOverride(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)
	forceTrue := true

	_, err := s.SetTymuxGlobalOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxGlobalOverrideRequest{
		ForceTymux: &forceTrue,
	}))
	require.NoError(t, err)

	resp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.GlobalOverride)
	assert.True(t, *resp.Msg.GlobalOverride)
}

func TestCompleteTymuxRollbackRehearsal_PersistsTimestamp(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)

	resp, err := s.CompleteTymuxRollbackRehearsal(context.Background(), connect.NewRequest(&sessionv1.CompleteTymuxRollbackRehearsalRequest{}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.RollbackRehearsalCompletedAt)
	assert.False(t, resp.Msg.RollbackRehearsalCompletedAt.AsTime().IsZero())

	// A fresh service instance backed by the same on-disk config sees the
	// persisted timestamp — confirms SaveConfig actually wrote it, not just
	// in-memory state on this *TymuxRolloutService.
	s2 := NewTymuxRolloutService()
	resp2, err := s2.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	require.NotNil(t, resp2.Msg.RollbackRehearsalCompletedAt)
	assert.Equal(t, resp.Msg.RollbackRehearsalCompletedAt.AsTime(), resp2.Msg.RollbackRehearsalCompletedAt.AsTime())
}

// TestSetTymuxSessionOverride_RoundTrips confirms a set override is both
// returned directly and visible via a subsequent GetTymuxRolloutStatus call,
// and that clearing it (an unset ForceTymux) removes it from both — Phase
// 4's config.SetTymuxSessionOverride/TymuxSessionOverrides accessors now
// back this handler for real (see stream_hub_rollout_service_test.go's
// TestSetStreamHubSessionOverride_SetsAndClears for the precedent this
// mirrors).
func TestSetTymuxSessionOverride_RoundTrips(t *testing.T) {
	s := newIsolatedTymuxRolloutService(t)
	forceTrue := true

	resp, err := s.SetTymuxSessionOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxSessionOverrideRequest{
		SessionName: "canary-session",
		ForceTymux:  &forceTrue,
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.SessionOverrides, 1)
	assert.Equal(t, "canary-session", resp.Msg.SessionOverrides[0].SessionName)
	assert.True(t, resp.Msg.SessionOverrides[0].ForceTymux)

	// The override is visible via a fresh GetTymuxRolloutStatus call too, not
	// just in the mutating RPC's own response.
	statusResp, err := s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	require.Len(t, statusResp.Msg.SessionOverrides, 1)
	assert.Equal(t, "canary-session", statusResp.Msg.SessionOverrides[0].SessionName)
	assert.True(t, statusResp.Msg.SessionOverrides[0].ForceTymux)

	// Unset ForceTymux clears the override (config.SetTymuxSessionOverride's
	// nil-means-clear convention).
	resp, err = s.SetTymuxSessionOverride(context.Background(), connect.NewRequest(&sessionv1.SetTymuxSessionOverrideRequest{
		SessionName: "canary-session",
	}))
	require.NoError(t, err)
	assert.Empty(t, resp.Msg.SessionOverrides)

	statusResp, err = s.GetTymuxRolloutStatus(context.Background(), connect.NewRequest(&sessionv1.GetTymuxRolloutStatusRequest{}))
	require.NoError(t, err)
	assert.Empty(t, statusResp.Msg.SessionOverrides)
}

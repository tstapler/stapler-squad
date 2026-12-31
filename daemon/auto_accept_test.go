package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/writelease"
)

type gateStub struct{ err error }

func (g gateStub) CheckFreeformWrite() error { return g.err }

func TestAutoAccept_should_PressEnterOnADialog_Only_When_TheOwnerEnabledAutoYesAndNoApprovalWaits(t *testing.T) {
	t.Parallel()
	dialog := gateStub{writelease.ErrDialogPending}
	for name, tc := range map[string]struct {
		pane            gateStub
		gate, ownerSaid bool
		approvalWaiting bool
		want            int
	}{
		"gate on, owner enabled":                   {pane: dialog, gate: true, ownerSaid: true, want: 1},
		"gate on, owner enabled, approval waiting": {pane: dialog, gate: true, ownerSaid: true, approvalWaiting: true},
		"gate on, only the daemon set auto-yes":    {pane: dialog, gate: true},
		"gate on, clear pane":                      {gate: true, want: 1},
		"gate off behaves as before":               {approvalWaiting: true, want: 1},
	} {
		taps := 0
		autoAccept(tc.pane, autoYesPolicy{
			gateOn: tc.gate, ownerEnabled: func() bool { return tc.ownerSaid },
			approvalWaiting: func() bool { return tc.approvalWaiting },
		}, func() { taps++ })
		assert.Equal(t, tc.want, taps, name)
	}
}

func TestApprovalWaiting_should_ReportOnlyLiveApprovalsOfThatSession(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pending_approvals.json")
	live, stale := time.Now().Add(time.Minute).Format(time.RFC3339), time.Now().Add(-time.Minute).Format(time.RFC3339)
	write := func(body string) { require.NoError(t, os.WriteFile(path, []byte(body), 0o600)) }

	assert.False(t, approvalWaiting(path, "a-title"), "no file, nothing waits")
	write(`[{"id":"1","session_id":"a-title","expires_at":"` + live + `"},` +
		`{"id":"2","session_id":"b-title","expires_at":"` + stale + `"}]`)
	assert.True(t, approvalWaiting(path, "a-title", "a-uuid"))
	assert.False(t, approvalWaiting(path, "b-title"), "its hook stopped waiting")
	assert.False(t, approvalWaiting(path, "c-title"))

	write(`[{"id":"3","session_id":"unknown","expires_at":"` + live + `"}]`)
	assert.True(t, approvalWaiting(path, "c-title"), "it could be this session's")
	write("not json")
	assert.True(t, approvalWaiting(path, "c-title"), "cannot tell, so hold back")
}

type sessionStub struct{ data *domain.InstanceData }

func (s sessionStub) Get(context.Context, string) (*domain.InstanceData, error) {
	if s.data == nil {
		return nil, errors.New("not found")
	}
	return s.data, nil
}

func TestAutoYesEnabled_should_FollowTheStoredSettingOfThatSameSession(t *testing.T) {
	t.Parallel()
	stored := sessionStub{&domain.InstanceData{UUID: "u1", AutoYes: true}}
	assert.True(t, autoYesEnabled(stored, "t", "u1"))
	assert.False(t, autoYesEnabled(stored, "t", "u0"), "recreated under the same title")
	assert.False(t, autoYesEnabled(sessionStub{&domain.InstanceData{UUID: "u1"}}, "t", "u1"))
	assert.False(t, autoYesEnabled(sessionStub{}, "t", "u1"))
}

type autoYesRecorder struct{ set []bool }

func (r *autoYesRecorder) SetAutoYes(v bool) { r.set = append(r.set, v) }

func TestAssumeAutoYes_should_ForceItOn_Only_When_TheWriteGateIsOff(t *testing.T) {
	t.Parallel()
	off, on := &autoYesRecorder{}, &autoYesRecorder{}
	assumeAutoYes(off, false)
	assumeAutoYes(on, true)
	assert.Equal(t, []bool{true}, off.set)
	assert.Empty(t, on.set, "under the gate the stored value stands")
}

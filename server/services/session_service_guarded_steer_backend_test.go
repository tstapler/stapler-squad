package services

// These run the real pane-ownership check (no verifyPane override).

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// recordingTymuxManager lets a real TymuxBackend record what it is asked to type.
type recordingTymuxManager struct {
	tymux.TymuxManager // nil; unused methods must not be called
	rec                *steerRecordingPM
	id                 string
}

func (m recordingTymuxManager) GetSessionIdentifier() string        { return m.id }
func (m recordingTymuxManager) GetPanePID() (int32, error)          { return m.rec.GetPanePID() }
func (m recordingTymuxManager) HasSession() bool                    { return true }
func (m recordingTymuxManager) IsAlive() bool                       { return true }
func (m recordingTymuxManager) CapturePaneContent() (string, error) { return "> ", nil }
func (m recordingTymuxManager) HasMeaningfulContent(c string) bool {
	return m.rec.HasMeaningfulContent(c)
}
func (m recordingTymuxManager) FilterBanners(c string) (string, int) { return m.rec.FilterBanners(c) }
func (m recordingTymuxManager) SendKeys(k string) (int, error)       { return m.rec.SendKeys(k) }
func (m recordingTymuxManager) HasUpdated() (bool, bool, string)     { return m.rec.HasUpdated() }

func TestSteerSessionGuarded_should_DeliverPrompt_When_BackendIsTymux(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	rec := &steerRecordingPM{}
	pm := procbackend.NewTymuxBackend(recordingTymuxManager{rec: rec, id: uuid.NewString()})
	inst := instance.NewStartedInstanceForTest(t, "guarded-tymux", pm)
	inst.UUID = uuid.NewString()
	instance.FinishInstanceForTest(inst)
	svctest.AddInstanceToPoller(fix.poller, inst)
	fix.svc.guardedSteer.ready = func(*instance.Instance) notReadyReason { return notReadyNone }

	out, err := fix.svc.SteerSessionGuarded(context.Background(), inst.GetStableID(), "sigA", "fix the PR")

	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out)
	require.NotEmpty(t, rec.writes())
	assert.Equal(t, "fix the PR", rec.writes()[0])
}

func TestSteerInstanceGuarded_should_Refuse_When_TmuxPaneReportsAnotherOwner(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available")
	}
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	name := fmt.Sprintf("ssq-steer-owner-%d-%d", os.Getpid(), time.Now().UnixNano())
	tmuxSession, cleanup := tmux.NewTmuxSessionWithPrefixAndCleanup(name, "sleep 60", "staplersquad_test_")
	t.Cleanup(func() { assert.NoError(t, cleanup()) })
	require.NoError(t, tmuxSession.Start(t.TempDir()))

	inst := instance.NewWithData(fields.Data{Title: name, UUID: uuid.NewString()})
	_ = inst.PMForTest()
	inst.SetTmuxSession(tmuxSession)
	args := tmux.ResolveSocket("").Args("set-environment", "-t", inst.GetTmuxSessionName(), "STAPLER_SESSION_UUID", uuid.NewString())
	out, err := safeexec.CommandContext(context.Background(), tmux.Binary(), args...).CombinedOutput()
	require.NoErrorf(t, err, "tmux set-environment: %s", out)
	fix.svc.guardedSteer.ready = func(*instance.Instance) notReadyReason { return notReadyNone }
	writes := 0
	fix.svc.guardedSteer.write = func(context.Context, *instance.Instance, string) error { writes++; return nil }

	outcome, err := fix.svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")

	require.ErrorIs(t, err, access.ErrSteerPaneOwnership)
	assert.ErrorContains(t, err, "pane ownership mismatch")
	assert.Equal(t, access.SteerFailed, outcome)
	assert.Zero(t, writes)
}

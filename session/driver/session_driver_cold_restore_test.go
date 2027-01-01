package driver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tagging"
	"github.com/tstapler/stapler-squad/session/writelease"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// typedRecorder records everything typed into the pane.
type typedRecorder struct {
	stuckDialogProcessManager
	mu    sync.Mutex
	typed strings.Builder
}

func (r *typedRecorder) record(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.typed.WriteString(s)
}

func (r *typedRecorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.typed.String()
}

func (r *typedRecorder) SendKeys(keys string) (int, error) {
	r.record(keys)
	return len(keys), nil
}

func (r *typedRecorder) SendInputViaControlMode(_ context.Context, data []byte) error {
	r.record(string(data))
	return nil
}

func (r *typedRecorder) SendPromptWithEnter(p string) error {
	r.record(p)
	return nil
}

// The resumed pane shows the old conversation, and the prompt was "sent" in the old process:
// neither may suppress the continuation.
func TestStartSessionDriverWithContinuation_ShouldTypeThePrompt_WhenTheConversationAlreadyExists(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	t.Setenv("HOME", t.TempDir())
	shrinkDriverTiming(t)
	pm := &typedRecorder{stuckDialogProcessManager: stuckDialogProcessManager{dialogText: "⎿  $0.42\n> "}}
	inst := instance.NewWithData(fields.Data{
		Title: "cold-restore-continuation", Status: domain.Active, Tags: []string{tagging.TagBacklogWork},
	}).WithProcessManagerForTest(pm)
	inst.MarkStarted()
	inst.SetInitialPromptSentAt(time.Now().Add(-time.Hour))
	source := pisession.NewPiStatusSource(inst.Title, nil)
	source.SetStatusForTest(detection.StatusIdle)
	manager := statusmgr.NewInstanceStatusManager()
	manager.RegisterPiStatusSource(inst.Title, source)
	inst.SetStatusManager(manager)
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})

	StartSessionDriverWithContinuation(inst, "/tmp", "continue the interrupted work")

	wait.RequireEventually(t, func() bool { return strings.Contains(pm.text(), "continue the interrupted work") },
		10*time.Second, 10*time.Millisecond, "continuation prompt never typed")
	assert.True(t, inst.Driver().Running())
}

// A held Enter leaves the text in the composer. The existing conversation must not count it sent.
func TestStartSessionDriverWithContinuation_ShouldNotRecordItSent_WhenEnterIsWithheld(t *testing.T) {
	// Not t.Parallel(): swaps the package-wide submit func and driver timing.
	home := t.TempDir()
	t.Setenv("HOME", home)
	shrinkDriverTiming(t)
	var submits atomic.Int32
	original := submitInitialPrompt
	submitInitialPrompt = func(_ context.Context, _ *instance.Instance, lease *writelease.HeldLease, _ string) error {
		lease.Release()
		submits.Add(1)
		return writelease.ErrEnterWithheld
	}
	t.Cleanup(func() { submitInitialPrompt = original })
	pm := &typedRecorder{stuckDialogProcessManager: stuckDialogProcessManager{dialogText: "> "}}
	inst := instance.NewWithData(fields.Data{
		UUID: "withheld-uuid", Title: "cold-restore-withheld", Status: domain.Active, Tags: []string{tagging.TagBacklogWork},
	}).WithProcessManagerForTest(pm)
	inst.MarkStarted()
	projects := filepath.Join(home, ".claude", "projects", "p")
	require.NoError(t, os.MkdirAll(projects, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projects, "c.jsonl"), []byte(`{"sessionId":"withheld-uuid"}`), 0o600))
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})

	StartSessionDriverWithContinuation(inst, "/tmp", "continue")
	wait.RequireEventually(t, func() bool { return submits.Load() == 1 }, 10*time.Second, 10*time.Millisecond, "never submitted")
	ticked := pm.contentCalls.Load()
	wait.RequireEventually(t, func() bool { return pm.contentCalls.Load() >= ticked+5 }, 10*time.Second, 10*time.Millisecond, "driver stopped ticking")

	assert.True(t, inst.GetInitialPromptSentAt().IsZero(), "withheld prompt recorded as sent")
	assert.Equal(t, int32(1), submits.Load(), "withheld prompt retyped")
}

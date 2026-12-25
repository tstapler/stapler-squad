package instance

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

type deadPanePM struct {
	noopProcessManager
	code int
}

func (p deadPanePM) PaneExitStatus() (int, string, bool) { return p.code, "", true }

type reasonListener struct{ reasons []string }

func (l *reasonListener) OnLifecycleEvent(_ domain.LifecycleEvent, reason string) {
	l.reasons = append(l.reasons, reason)
}

func TestInstanceOnExitCallback_should_ReportThePaneStatus_When_ItIsKnown(t *testing.T) {
	t.Parallel()
	for code, want := range map[int]string{0: domain.EndReasonClean, 2: domain.EndReasonCrash} {
		inst := NewWithData(fields.Data{Title: "exit-status", Status: domain.Paused})
		inst.SetProcessManagerForTest(deadPanePM{code: code})
		listener := &reasonListener{}
		inst.RegisterLifecycleListener(listener)

		instanceOnExitCallback(inst)("control-mode-%exit")

		assert.Len(t, listener.reasons, 1)
		assert.Equal(t, want, domain.ClassifyLifecycleExitReason(listener.reasons[0]), "exit code %d", code)
	}
}

// Destroy runs off the actor, so it can land while RestoreProcess waits in the mailbox.
func TestReplaceRetiredHandle_should_Refuse_When_DestroyLandedWhileQueued(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "destroyed", Status: domain.Active})
	inst.destroyed.Store(true)

	assert.ErrorIs(t, replaceRetiredHandleLocked(&instanceState{inst: inst}), ErrSessionDeleted)
}

// A concurrent restore already installed a live handle: nothing to replace or refuse.
func TestReplaceRetiredHandle_should_DoNothing_When_TheHandleWasAlreadyReplaced(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "replaced", Status: domain.Paused})
	inst.SetProcessManagerForTest(noopProcessManager{})

	assert.NoError(t, replaceRetiredHandleLocked(&instanceState{inst: inst}))
}

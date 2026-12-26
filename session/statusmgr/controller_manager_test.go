package statusmgr

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/claudectl"
)

// A renamed session's controller must be found, and later unregistered, under its new title.
func TestRetitle_should_MoveTheControllersRegistration(t *testing.T) {
	t.Parallel()
	var cm ControllerManager
	mgr := NewInstanceStatusManager()
	cm.SetStatusManager(mgr)
	ctrl := &claudectl.ClaudeController{}
	mgr.RegisterController("old", ctrl)
	cm.SetController(ctrl)

	cm.Retitle("old", "new")

	got, underNew := mgr.GetController("new")
	_, underOld := mgr.GetController("old")
	assert.True(t, underNew)
	assert.Same(t, ctrl, got)
	assert.False(t, underOld)
}

func TestRetitle_should_DoNothing_When_NoControllerIsRunning(t *testing.T) {
	t.Parallel()
	var cm ControllerManager
	mgr := NewInstanceStatusManager()
	cm.SetStatusManager(mgr)

	cm.Retitle("old", "new")

	_, underNew := mgr.GetController("new")
	assert.False(t, underNew)
}

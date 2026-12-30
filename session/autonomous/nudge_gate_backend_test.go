package autonomous

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudectl/claudectltest"
)

// A non-tmux pane is addressed by its own session id, so the nudge gate must
// not ask tmux who owns it.
func TestVerifyNudgeSafeToWrite_should_Allow_When_BackendIsNotTmux(t *testing.T) {
	t.Parallel()
	cc, _ := claudectltest.NewController("I've fixed the null check in validator.go.\n> ")
	inst := nudgeGateTestInstance(cc)
	inst.SetProcessManagerForTest(nonTmuxProcessManager{&fakeSendKeysProcessManager{}})

	require.NoError(t, VerifyNudgeSafeToWrite(context.Background(), inst))
}

type nonTmuxProcessManager struct{ *fakeSendKeysProcessManager }

func (nonTmuxProcessManager) GetSessionIdentifier() string {
	return "ffce9ceb-176d-4a06-8bc6-4a6a3d93babe"
}

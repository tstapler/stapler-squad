package tmux

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
)

// Close is our own kill: the control mode reader that then sees the session end
// must not report it as an exit.
func TestClose_should_SilenceControlModeExit_When_ReaderSeesTheSessionEnd(t *testing.T) {
	t.Parallel()
	for _, v2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("v2=%v", v2), func(t *testing.T) {
			t.Parallel()
			sess, _, rec := newControlModeOutputTestSession(t)
			sess.cmdExec = MockCmdExec{}

			require.NoError(t, sess.Close())

			exit := sess.processControlModeLineWithV2("%exit", v2)
			if v2 {
				sess.endControlModeGenerationV2(trace.SpanFromContext(context.Background()), sess.classifyControlModeExit(), exit.message)
			}

			assert.Zero(t, rec.count(), "reason %q", rec.last())
		})
	}
}

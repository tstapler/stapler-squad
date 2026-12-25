package tmux

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A viewer disconnect must not silence the generation a later viewer starts on the same handle.
func TestControlMode_should_ReportTheExit_When_ReattachedAfterStopControlMode(t *testing.T) {
	for _, v2 := range []string{"false", "true"} {
		t.Run("v2="+v2, func(t *testing.T) {
			t.Setenv("STAPLER_SQUAD_TMUX_LIFECYCLE_V2", v2)
			const gauge = "session_lifecycle_active_generations"
			baseline := sumTmuxControlModeMetric(t, collectLifecycleMetric(t, gauge), "")
			sess, _, rec := newStoppableControlModeTestSession(t)
			first := startReader(sess)
			assert.NoError(t, sess.StopControlMode())
			waitReaderDone(t, first)

			pr, pw := io.Pipe()
			sess.controlModeStdout, sess.controlModeDone, sess.controlModeExited = pr, make(chan struct{}), false
			second := startReader(sess)
			assert.NoError(t, pw.Close())
			waitReaderDone(t, second)

			assert.Equal(t, 1, rec.count(), "exits reported")
			assert.Equal(t, baseline, sumTmuxControlModeMetric(t, collectLifecycleMetric(t, gauge), ""), "open spans")
		})
	}
}

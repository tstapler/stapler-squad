package tmux

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every capture-pane variant of a remote session must run on the remote host: the local tmux has
// no such pane, so the local call failed on every poll and flooded the subprocess-failure gauge.
func TestCapturePane_should_RunThroughRunner_When_RunnerIsRemote(t *testing.T) {
	t.Parallel()
	for name, capture := range map[string]func(*TmuxSession) (string, error){
		"content":     func(s *TmuxSession) (string, error) { return s.CapturePaneContent() },
		"contextual":  func(s *TmuxSession) (string, error) { return s.CapturePaneContentContext(context.Background()) },
		"priority":    func(s *TmuxSession) (string, error) { return s.CapturePaneContentPriority() },
		"raw":         func(s *TmuxSession) (string, error) { return s.CapturePaneContentRaw() },
		"raw_fast":    func(s *TmuxSession) (string, error) { return s.CapturePaneContentRawPriority(context.Background()) },
		"with_option": func(s *TmuxSession) (string, error) { return s.CapturePaneContentWithOptions("-", "-") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runner := &scriptedRemoteRunner{}
			sess := newRemoteSession(t, "rc-"+name, runner)
			runner.reply = func(cmd string) ([]byte, error) {
				switch {
				case strings.Contains(cmd, "list-sessions"):
					return []byte(sess.sanitizedName + "\n"), nil
				case strings.Contains(cmd, "capture-pane"):
					return []byte("remote pane text"), nil
				}
				return nil, errors.New("unexpected command " + cmd)
			}

			got, err := capture(sess)

			require.NoError(t, err)
			assert.Equal(t, "remote pane text", got)
			assert.True(t, runner.ran("capture-pane"))
			assert.True(t, runner.ran("-t "+sess.sanitizedName))
		})
	}
}

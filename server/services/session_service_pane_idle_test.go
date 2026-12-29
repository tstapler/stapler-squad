package services

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// A rendered idle Claude Code screen: blank rows below, ANSI colour, a finished-turn marker.
const idlePaneScreen = "  All PR checks had passed.\n\n\x1b[2m✻ Baked for 6m 7s · done 10:19 AM\x1b[0m\n\n" +
	"────────────\n❯ \n────────────\n  ⏵⏵ auto mode on (shift+tab to cycle) · ← 2 agents\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n"

// With no stream-derived status (no controller, as after a restart), the rendered
// screen of a quiet session decides whether an unattended write is safe.
func TestInstanceReadyForSteer_FallsBackToRenderedPane(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		screen string
		err    error
		age    time.Duration
		want   notReadyReason
	}{
		"idle prompt":          {screen: idlePaneScreen, age: time.Hour, want: notReadyNone},
		"still working":        {screen: "✻ Baked for 6m 7s\n\n✶ Pondering… (12s · esc to interrupt)\n❯ \n", age: time.Hour, want: notReadyNoStatusSource},
		"draft in the prompt":  {screen: "✻ Baked for 6m 7s\n────\n❯ half typed\n────\n", age: time.Hour, want: notReadyNoStatusSource},
		"just produced output": {screen: idlePaneScreen, age: time.Second, want: notReadyNoStatusSource},
		"capture fails":        {err: errors.New("no pane"), age: time.Hour, want: notReadyNoStatusSource},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := instance.NewWithData(fields.Data{Title: "s", Program: "claude", CreatedAt: time.Now().Add(-tc.age)})
			svc := &SessionService{statusManager: statusmgr.NewInstanceStatusManager()}
			svc.guardedSteer.capture = func(*instance.Instance) (string, error) { return tc.screen, tc.err }
			assert.Equal(t, tc.want, svc.instanceReadyForSteer(inst))
		})
	}
}

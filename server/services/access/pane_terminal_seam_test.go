package access

import "github.com/tstapler/stapler-squad/session/pane"

// SendInput asserts the control-mode input for tmuxFallbackGate at runtime, where a missing
// method is a silent "always fall back to tmux"; pane.Terminal is what instances pass.
var (
	_ controlModeInput = pane.Terminal{}
	_ tmuxFallbackGate = pane.Terminal{}
)

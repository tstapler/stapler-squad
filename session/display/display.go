// Package display owns a session's virtual display (VNC) and browser screencast (CDP)
// managers. session/instance holds a State by value and hands out a Display view from
// Display(). It never imports session/instance or server.
package display

import (
	"github.com/tstapler/stapler-squad/session/cdp"
	"github.com/tstapler/stapler-squad/session/vnc"
)

// Host is what display reads from, and reports to, the session that owns it. Values are
// read at the moment of use.
type Host interface {
	// StableID names the session in manager configs.
	StableID() string
	Title() string
	// NotifyStateChange tells watchers the VNC or CDP state changed.
	NotifyStateChange(reason string)
}

// State is one session's display managers, held by value on the session. The zero value
// has none: every lifecycle method is a no-op and the manager accessors return nil.
type State struct {
	vnc vnc.VNCProcessManager
	cdp cdp.CDPStreamManager
}

// NewState builds a State around existing managers, for tests that substitute fakes.
func NewState(vncManager vnc.VNCProcessManager, cdpManager cdp.CDPStreamManager) State {
	return State{vnc: vncManager, cdp: cdpManager}
}

// View binds s to the session it belongs to.
func (s *State) View(host Host) Display {
	return Display{state: s, host: host}
}

// Display is the display operations of one session. It is a view: copies share the same State.
type Display struct {
	state *State
	host  Host
}

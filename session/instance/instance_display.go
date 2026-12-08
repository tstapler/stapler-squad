package instance

import (
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/display"
)

// Display returns the VNC and CDP operations of this instance.
func (i *Instance) Display() display.Display {
	return i.displayState.View(displayHost{i})
}

// displayHost feeds display the same live fields it read when these were Instance methods.
type displayHost struct{ i *Instance }

func (h displayHost) StableID() string { return h.i.GetStableID() }
func (h displayHost) Title() string    { return h.i.Snapshot().Title }

// NotifyStateChange re-uses the status-change callback (wired by the reactive queue manager
// through SetStatusChangeCallback) to refresh the queue and emit a WatchSessions SessionUpdated
// event. StatusIdle is only a carrier: the event holds the full session state.
func (h displayHost) NotifyStateChange(reason string) {
	var fn func(detection.DetectedStatus, string)
	h.i.onStatusChange.Read(func(f func(detection.DetectedStatus, string)) {
		fn = f
	})
	if fn != nil {
		fn(detection.StatusIdle, reason)
	}
}

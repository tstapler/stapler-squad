package instance

// Instance's side of session/scrollfwd: the Host port its Scroll reads.

import (
	"context"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/scrollfwd"
)

// Scroll returns the instance's scroll-forwarding surface over its scroll lease.
func (i *Instance) Scroll() scrollfwd.Scroll { return scrollfwd.New(&i.scroll, scrollHost{i}) }

// scrollHost adapts Instance to scrollfwd.Host without widening Instance's own API.
type scrollHost struct{ i *Instance }

var _ scrollfwd.Host = scrollHost{}

func (h scrollHost) Program() string       { return h.i.GetProgram() }
func (h scrollHost) Title() string         { return h.i.Snapshot().Title }
func (h scrollHost) AltScreenActive() bool { return h.i.GetAltScreenActive() }

func (h scrollHost) DetectedStatusInfo() (detection.DetectedStatus, bool) {
	return h.i.GetDetectedStatusInfo()
}

func (h scrollHost) SendInputViaControlMode(ctx context.Context, data []byte) error {
	return h.i.Terminal().SendInputViaControlMode(ctx, data)
}

func (h scrollHost) CapturePaneContentPriority() (string, error) {
	return h.i.Terminal().CapturePaneContentPriority()
}

func (h scrollHost) GetScrollbackHistory(startLine, endLine string) (string, error) {
	return h.i.Terminal().GetScrollbackHistory(startLine, endLine)
}

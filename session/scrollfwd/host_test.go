package scrollfwd

import (
	"context"

	"github.com/tstapler/stapler-squad/session/detection"
)

// fakeHost is a scrollfwd.Host test double; the zero value is a Claude session in the alternate
// screen with an active controller reporting StatusUnknown.
type fakeHost struct {
	program    string
	altScreen  bool
	status     detection.DetectedStatus
	noCtrl     bool
	scrollback string
	captureSeq []string
	sent       [][]byte

	// sendErr and captureErr fail the next send or capture once.
	sendErr    error
	captureErr error
	// blockCapture, if set, makes the first capture signal started and then wait for release.
	blockCapture *captureBlock

	scrollbackCalls []string
}

func (h *fakeHost) Program() string       { return h.program }
func (h *fakeHost) Title() string         { return "fake" }
func (h *fakeHost) AltScreenActive() bool { return h.altScreen }

func (h *fakeHost) DetectedStatusInfo() (detection.DetectedStatus, bool) {
	return h.status, !h.noCtrl
}

func (h *fakeHost) SendInputViaControlMode(_ context.Context, data []byte) error {
	if err := h.sendErr; err != nil {
		h.sendErr = nil
		return err
	}
	h.sent = append(h.sent, append([]byte(nil), data...))
	return nil
}

// CapturePaneContentPriority returns captureSeq in order, repeating the last entry once exhausted.
func (h *fakeHost) CapturePaneContentPriority() (string, error) {
	if b := h.blockCapture; b != nil {
		h.blockCapture = nil
		close(b.started)
		<-b.release
	}
	if err := h.captureErr; err != nil {
		h.captureErr = nil
		return "", err
	}
	if len(h.captureSeq) == 0 {
		return "", nil
	}
	v := h.captureSeq[0]
	if len(h.captureSeq) > 1 {
		h.captureSeq = h.captureSeq[1:]
	}
	return v, nil
}

func (h *fakeHost) GetScrollbackHistory(startLine, endLine string) (string, error) {
	h.scrollbackCalls = append(h.scrollbackCalls, startLine+","+endLine)
	return h.scrollback, nil
}

// captureBlock holds a fake capture mid-flight so a test can act while ForwardScroll waits on it.
type captureBlock struct{ started, release chan struct{} }

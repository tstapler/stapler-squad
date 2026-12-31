package instance

// Instance's side of session/pane: the Host port its Terminal reads, and the
// forwarders that claudectl and the lease-carrying submit interfaces need.

import (
	"context"
	"os"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/pane"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

// Terminal returns the instance's terminal surface. It is a view: every call
// reads the instance's current process manager and lifecycle state.
func (i *Instance) Terminal() pane.Terminal { return pane.New(paneHost{i}) }

// paneHost adapts Instance to pane.Host without widening Instance's own API.
type paneHost struct{ i *Instance }

var _ pane.Host = paneHost{}

func (h paneHost) Manager() proccontract.ProcessManager { return h.i.pm() }

// WiredManager reads the field under pmMu, so a restart's swap is never observed half-made, and
// does not build the default backend.
func (h paneHost) WiredManager() proccontract.ProcessManager { return h.i.wiredManager() }

func (i *Instance) wiredManager() proccontract.ProcessManager {
	i.pmMu.Lock()
	defer i.pmMu.Unlock()
	return i.processManager
}

func (h paneHost) Started() bool       { return h.i.started().Load() }
func (h paneHost) Gate() domain.Status { return h.i.gateStatus() }
func (h paneHost) Title() string       { return h.i.Snapshot().Title }
func (h paneHost) UUID() string        { return h.i.Snapshot().UUID }
func (h paneHost) AutoYes() bool       { return h.i.Snapshot().AutoYes }

func (h paneHost) Snapshot() *domain.InstanceSnapshot { return h.i.Snapshot() }

func (h paneHost) ExecutionTarget() proccontract.ExecutionTarget { return h.i.executionTarget() }

func (h paneHost) RecentOutput(n int) ([]byte, bool) {
	ctrl := h.i.GetController()
	if ctrl == nil {
		return nil, false
	}
	return ctrl.GetRecentOutput(n), true
}

func (h paneHost) RecordOutput(content string) { h.i.UpdateTerminalTimestamps(content, false) }

func (h paneHost) SetAltScreenActiveBootstrap(active bool) { h.i.SetAltScreenActiveBootstrap(active) }

// The forwarders below stay on Instance because the interfaces that name them
// (claudectl.InstanceContext, writelease.PaneSubmitter) also name non-pane methods.

// CapturePaneContent forwards to pane.Terminal.CapturePaneContent.
func (i *Instance) CapturePaneContent() (string, error) { return i.Terminal().CapturePaneContent() }

// CapturePaneContentContext forwards to pane.Terminal.CapturePaneContentContext.
func (i *Instance) CapturePaneContentContext(ctx context.Context) (string, error) {
	return i.Terminal().CapturePaneContentContext(ctx)
}

// GetPTYReader forwards to pane.Terminal.GetPTYReader.
func (i *Instance) GetPTYReader() (*os.File, error) { return i.Terminal().GetPTYReader() }

// HasUpdated forwards to pane.Terminal.HasUpdated.
func (i *Instance) HasUpdated() (updated bool, hasPrompt bool) { return i.Terminal().HasUpdated() }

// Preview forwards to pane.Terminal.Preview.
func (i *Instance) Preview() (string, error) { return i.Terminal().Preview() }

// SendKeys forwards to pane.Terminal.SendKeys.
func (i *Instance) SendKeys(keys string) error { return i.Terminal().SendKeys(keys) }

// SendKeysN forwards to pane.Terminal.SendKeysN.
func (i *Instance) SendKeysN(keys string) (int, error) { return i.Terminal().SendKeysN(keys) }

// WriteToPTY forwards to pane.Terminal.WriteToPTY.
func (i *Instance) WriteToPTY(data []byte) (int, error) { return i.Terminal().WriteToPTY(data) }

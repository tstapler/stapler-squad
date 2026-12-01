// Package pane is the terminal surface of one session: liveness, capture,
// input, resize and control-mode streaming over the session's process manager.
package pane

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/streamhub"
)

// Host is what a Terminal reads from the session that owns the pane. The session
// owns the process manager (a restart swaps it), so a Terminal caches nothing.
type Host interface {
	// Manager returns the process manager, building the default backend if none is wired.
	Manager() proccontract.ProcessManager
	// WiredManager returns the process manager as it is, without the lock or the lazy
	// build; capability probes use it and treat nil as "not capable".
	WiredManager() proccontract.ProcessManager
	Started() bool
	// Gate is the status the I/O gates read; it never waits on the session's lock.
	Gate() domain.Status
	Title() string
	UUID() string
	AutoYes() bool
	Snapshot() *domain.InstanceSnapshot
	ExecutionTarget() proccontract.ExecutionTarget
	// RecentOutput returns the controller's PTY tail; ok is false with no controller.
	RecentOutput(n int) (data []byte, ok bool)
	// RecordOutput updates the session's terminal timestamps from changed pane content.
	RecordOutput(content string)
	SetAltScreenActiveBootstrap(active bool)
}

// Terminal is a view over a Host; it holds no state of its own.
type Terminal struct{ host Host }

// New returns the terminal surface of host.
func New(host Host) Terminal { return Terminal{host: host} }

// The hub and the stream handlers assert the optional capabilities at runtime,
// where a missing method is a silent false rather than a build error.
var (
	_ streamhub.SessionController    = Terminal{}
	_ streamhub.FullStateSnapshotter = Terminal{}
	_ streamhub.ActivityHinter       = Terminal{}
	_ streamhub.InStreamResyncer     = Terminal{}
)

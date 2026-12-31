// Package record holds the part of a session's state that must stay private to the compiler: the
// instance lock, the lock-free snapshot pointer, the actor mailbox pointer, the status mirror, the
// started flag, the creation fencing and the Claude conversation state, next to the exported data
// block, plus the code that works only on them: the actor Mailbox, BuildSnapshot and the writers.
//
// It is internal to session/instance. Instance embeds Record under the unexported alias rec, and
// the core is reachable only through this package (MuRef and friends), so code outside
// session/instance can neither name the lock nor replace the embedded record wholesale. It imports
// only session/domain and the fields package.
package record

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// data is the unexported embedding name for fields.Data: the exported fields stay promoted
// (inst.Title) while the whole block cannot be named or replaced from outside.
type data = fields.Data

// Record is a session's exported data block plus the private core that guards and publishes it.
type Record struct {
	data
	core core
}

type core struct {
	// mu protects the mutable data fields (Status, Tags, Checkpoints, ReviewState timestamps,
	// GitHub PR fields, Artifacts, ...). Use the actor setters for writes and Snapshot() for
	// reads. Not reentrant: a function passed to the actor must not call it or Snapshot.
	mu sync.RWMutex
	// snapshot is a lock-free copy of all mutable fields, published by every mutator before it
	// releases mu. Load() is non-nil after construction.
	snapshot atomic.Pointer[domain.InstanceSnapshot]
	// statusMirror holds Status+1 for the terminal I/O gates (see gateStatus); zero means Status
	// has not been written since the struct literal.
	statusMirror atomic.Int32
	// started is read and written from many call sites (tmux lifecycle, hibernation, teardown,
	// serialization restore) that do not all hold mu; the atomic makes every access race-free.
	started atomic.Bool
	// creationProgressUpdatedAt records when CreationProgress was last set, so the stale-creation
	// sweeper can judge how far a killed process got. Persisted, unlike CreationProgress itself.
	creationProgressUpdatedAt time.Time
	// mb is the actor mailbox, nil until Bind; senders without one run inline.
	mb atomic.Pointer[Mailbox]
	// failureReason says why the async creation pipeline failed; meaningful only when Status is
	// Failed. Only TryForceStatusIfEpoch writes it.
	failureReason string
	// creationEpoch fences the async creation pipeline (ADR-002): bumped once per cancel or retry,
	// so a background writer holding an older epoch cannot overwrite a newer outcome.
	creationEpoch uint64
	// creationCancelFunc stops the in-progress Background Resolution Context. Process-local, so it
	// is nil for an instance loaded without a pipeline spawned in this process.
	creationCancelFunc context.CancelFunc
	// claude is the Claude conversation state with its own lock.
	claude claudeState
}

// WithData sets r's data block. Like a struct literal it publishes no snapshot.
func WithData(r *Record, d fields.Data) { r.data = d }

// MuRef returns r's instance lock.
func MuRef(r *Record) *sync.RWMutex { return &r.core.mu }

// SnapshotRef returns r's published snapshot pointer.
func SnapshotRef(r *Record) *atomic.Pointer[domain.InstanceSnapshot] { return &r.core.snapshot }

// StatusMirrorRef returns r's status mirror.
func StatusMirrorRef(r *Record) *atomic.Int32 { return &r.core.statusMirror }

// StartedRef returns r's started flag.
func StartedRef(r *Record) *atomic.Bool { return &r.core.started }

// CreationProgressUpdatedAtRef returns r's creation-progress timestamp.
func CreationProgressUpdatedAtRef(r *Record) *time.Time { return &r.core.creationProgressUpdatedAt }

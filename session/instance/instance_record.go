package instance

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// rec is the embedding name for record.Record. It is unexported so the exported fields stay
// promoted on Instance (inst.Title) while outside code can neither name the embedded record nor
// reach its lock; inside this package the lock is mu() and the other core fields follow it.
type rec = record.Record

func (i *Instance) mu() *sync.RWMutex { return record.MuRef(&i.rec) }

func (i *Instance) snapshot() *atomic.Pointer[domain.InstanceSnapshot] {
	return record.SnapshotRef(&i.rec)
}

func (i *Instance) statusMirror() *atomic.Int32 { return record.StatusMirrorRef(&i.rec) }

func (i *Instance) started() *atomic.Bool { return record.StartedRef(&i.rec) }

func (i *Instance) creationProgressUpdatedAt() *time.Time {
	return record.CreationProgressUpdatedAtRef(&i.rec)
}

// claudeSessionRef is the unsynchronized session data pointer, for construction, load and tests.
func (i *Instance) claudeSessionRef() **domain.ClaudeSessionData {
	return record.ClaudeSessionRef(&i.rec)
}

// NewWithData returns an Instance holding d. Like a bare struct literal it publishes no snapshot
// and starts no actor, and a keyed literal cannot set promoted fields, so literals go through this.
// Runtime fields are assigned afterwards.
func NewWithData(d fields.Data) *Instance {
	i := &Instance{}
	record.WithData(&i.rec, d)
	return i
}

package autonomysvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// otherHolder is a lease holder that is not a session; titles counts the WARNs.
type otherHolder struct{ titles int }

func (*otherHolder) LeaseSeedUUID() string { return "not-an-instance" }
func (h *otherHolder) LeaseSessionTitle() string {
	h.titles++
	return "not-an-instance"
}

// Not parallel: a nil include sweeps every lease in the process.
func TestScanLeaseWedges_ShouldWarnForAnyHolderButNotifyOnlySessions_WhenIncludeIsNil(t *testing.T) {
	bus := pkgevents.NewEventBus(64)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, _ := bus.Subscribe(ctx)

	var slot writelease.Slot
	holder := &otherHolder{}
	other, ok := slot.Try(holder, writelease.LeaseWriterOther)
	require.True(t, ok)
	t.Cleanup(other.Release)
	inst := instance.NewWithData(fields.Data{Title: "wedged", UUID: "uuid-nil-include"})
	lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterReply)
	require.True(t, ok)
	t.Cleanup(lease.Release)

	var linked []*instance.Instance
	ports := LeaseWedgePorts{
		Bus:          bus,
		LinkedItemID: func(i *instance.Instance) string { linked = append(linked, i); return "" },
	}
	at := time.Now().Add(writelease.LeaseWedgeWarnAfter + time.Second)
	assert.Zero(t, ScanLeaseWedges(at, func(*instance.Instance) bool { return false }, ports))
	assert.Zero(t, holder.titles, "an include filter admits sessions only")
	raised := ScanLeaseWedges(at, nil, ports)
	assert.Equal(t, 1, holder.titles, "a nil include still WARNs for a holder that is not a session")

	assert.Equal(t, 1, raised)
	assert.Equal(t, []*instance.Instance{inst}, linked)
	select {
	case ev := <-ch:
		assert.Equal(t, inst.UUID, ev.SessionID)
	case <-time.After(5 * time.Second):
		t.Fatal("no wedge notification was published")
	}
}

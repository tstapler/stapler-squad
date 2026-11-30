package autonomysvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/writelease"
)

type otherHolder struct{}

func (otherHolder) LeaseSeedUUID() string     { return "not-an-instance" }
func (otherHolder) LeaseSessionTitle() string { return "not-an-instance" }

// Not parallel: a nil include sweeps every lease in the process.
func TestScanLeaseWedges_ShouldRaiseOnlyForInstanceHolders_WhenIncludeIsNil(t *testing.T) {
	bus := pkgevents.NewEventBus(64)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, _ := bus.Subscribe(ctx)

	var slot writelease.Slot
	other, ok := slot.Try(otherHolder{}, writelease.LeaseWriterOther)
	require.True(t, ok)
	t.Cleanup(other.Release)
	inst := &instance.Instance{Title: "wedged", UUID: "uuid-nil-include"}
	lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterReply)
	require.True(t, ok)
	t.Cleanup(lease.Release)

	var linked []*instance.Instance
	raised := ScanLeaseWedges(time.Now().Add(writelease.LeaseWedgeWarnAfter+time.Second), nil, LeaseWedgePorts{
		Bus:          bus,
		LinkedItemID: func(i *instance.Instance) string { linked = append(linked, i); return "" },
	})

	assert.Equal(t, 1, raised)
	assert.Equal(t, []*instance.Instance{inst}, linked)
	select {
	case ev := <-ch:
		assert.Equal(t, inst.UUID, ev.SessionID)
	case <-time.After(5 * time.Second):
		t.Fatal("no wedge notification was published")
	}
}

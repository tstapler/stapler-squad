package instance

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

func TestInstanceHolder_ShouldBindLeasesToItsUUIDAndTitle_WhenBuiltWithoutAConstructor(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "port", UUID: "uuid-port"})
	assert.Equal(t, "uuid-port", inst.LeaseSeedUUID())
	assert.Equal(t, "port", inst.LeaseSessionTitle())
	assert.Equal(t, "uuid-port", inst.LeaseOwnerUUID())

	l, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterOther)
	require.True(t, ok)
	assert.Equal(t, "uuid-port", l.OwnerUUID())
	l.Release()

	anonymous := &Instance{}
	owner := anonymous.LeaseOwnerUUID()
	assert.NotEmpty(t, owner)
	assert.Equal(t, owner, anonymous.LeaseOwnerUUID())
}

func TestVerifyPaneOwnershipBeforeWrite_ShouldRefuse_WhenTheInstanceIsNil(t *testing.T) {
	t.Parallel()
	err := VerifyPaneOwnershipBeforeWrite(context.Background(), nil)
	require.EqualError(t, err, "nudge target session not found")
}

func TestVerifyPaneOwner_ShouldBeANoOp_WhenTheBackendIsNotTmux(t *testing.T) {
	t.Parallel()
	inst := (NewWithData(fields.Data{UUID: "uuid-native"})).WithProcessManagerForTest(&noopProcessManager{})
	require.NoError(t, inst.VerifyPaneOwner(context.Background()))
}

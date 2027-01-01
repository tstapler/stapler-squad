package claudectl

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/writelease"
)

type pendingContext struct {
	InstanceContext
}

func (pendingContext) HasPendingApproval() bool { return true }

// The embedded nil context panics on any write, so reaching one fails the test.
func TestRecoveryWrite_should_WriteNothing_When_AHookApprovalIsPending(t *testing.T) {
	t.Parallel()
	_, err := recoveryAccessor{pendingContext{}}.WriteToPTY([]byte("1\r"))
	assert.ErrorIs(t, err, writelease.ErrDialogPending)
}

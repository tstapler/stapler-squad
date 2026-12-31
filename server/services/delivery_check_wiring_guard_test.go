package services

import (
	_ "embed"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed session_service.go
var sessionServiceSource string

// Without this call the approval_delivery_check flag does nothing.
func TestSessionService_should_WireTheDeliveryCheckFlag(t *testing.T) {
	t.Parallel()
	assert.Contains(t, srctext.Uncommented(sessionServiceSource),
		"approvalStore.SetDeliveryCheck(func() bool { return config.FlagOn(config.FlagApprovalDeliveryCheck) })")
}

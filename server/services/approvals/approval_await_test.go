package approvals

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/approvalkit"
)

// A decision the RPC accepted must reach the hook even when the timer or the disconnect
// fires in the same instant.
func TestAwaitDecision_should_PreferAQueuedDecision_When_TheWaitAlsoEnded(t *testing.T) {
	t.Parallel()
	expired := make(chan time.Time)
	close(expired)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx     context.Context
		expired <-chan time.Time
	}{"timer": {context.Background(), expired}, "disconnect": {canceled, nil}} {
		for range 50 {
			store := approvalkit.NewApprovalStore("")
			approval := &approvalkit.PendingApproval{ID: "a", SessionID: "s", ExpiresAt: time.Now().Add(time.Hour)}
			require.NoError(t, store.Create(approval))
			require.NoError(t, store.Resolve("a", approvalkit.ApprovalDecision{Behavior: "allow"}))

			decision, ended := awaitDecision(tc.ctx, store, approval, tc.expired)

			assert.Equal(t, waitDecided, ended, name)
			assert.Equal(t, "allow", decision.Behavior, name)
		}
	}
}

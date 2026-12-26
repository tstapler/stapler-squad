package headless

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCallBlocking_should_NeitherResumeNorStoreASession_When_FreshSession(t *testing.T) {
	t.Parallel()
	result := `{"type":"result","session_id":"shared-1","result":"ok"}`
	runner := NewFakeRunner(result, `{"type":"result","session_id":"fresh-1","result":"ok"}`, result)
	pool := NewPoolWithRunner(PoolConfig{}, runner)
	call := func(opts CallOptions) {
		t.Helper()
		_, err := pool.CallBlocking(context.Background(), FeatureKeyReview, "sys", "user", opts, DiscardCost)
		require.NoError(t, err)
	}

	call(CallOptions{})                   // establishes the key's shared session
	call(CallOptions{FreshSession: true}) // must not resume it
	call(CallOptions{})                   // must still resume the first, not the fresh one

	assert.NotContains(t, runner.ArgsForCall(1), "--resume")
	assert.True(t, runner.ArgsContainSequence(1, "--system-prompt", "sys"))
	assert.True(t, runner.ArgsContainSequence(2, "--resume", "shared-1"))
}

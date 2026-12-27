package proccontract

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLazyRemoteTarget_should_FailWithoutRunningLocally_When_ResolverNotWired(t *testing.T) {
	t.Parallel()
	target := NewLazyRemoteExecutionTarget("dev-1", nil)

	_, err := target.Runner().Run(context.Background(), "", "true")
	_, _, _, startErr := target.Runner().Start(context.Background(), "", "true")
	_, ptyErr := target.PtyFactory().StartPty(context.Background(), nil, "", "true")

	assert.True(t, target.IsRemote())
	assert.Equal(t, "dev-1", target.Target().Name)
	require.ErrorIs(t, err, ErrRemoteResolverNotWired)
	require.ErrorIs(t, startErr, ErrRemoteResolverNotWired)
	require.ErrorIs(t, ptyErr, ErrRemoteResolverNotWired)
	assert.True(t, target.Runner().IsRemote())
}

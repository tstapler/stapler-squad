package cmdtransport

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStderrRing_should_KeepLast8192Bytes_When_Child_Writes200KiBThenExits1(t *testing.T) {
	t.Parallel()
	const total = 200 * 1024
	p, err := Start(context.Background(), helperArgv(t, "stderr-noise", "204800"), helperOpts())
	require.NoError(t, err)
	require.Error(t, p.Wait(), "exit status 1")
	want := noisePattern(total)[total-StderrLimit:]
	assert.Equal(t, want, p.StderrTail())
	require.NoError(t, p.Close())
}

func TestStderrRing_should_RetainWrappedTail_When_WritesCrossCapacity(t *testing.T) {
	t.Parallel()
	r := NewStderrRing(5)
	n, err := r.Write([]byte("abc"))
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	assert.Equal(t, "abc", string(r.Bytes()))
	_, _ = r.Write([]byte("defg"))
	assert.Equal(t, "cdefg", string(r.Bytes()))
	n, _ = r.Write([]byte("0123456789"))
	assert.Equal(t, 10, n, "Write reports the full length even when truncating")
	assert.Equal(t, "56789", string(r.Bytes()))
	_, _ = r.Write([]byte("x"))
	assert.Equal(t, "6789x", string(r.Bytes()))
}

func TestStderrRing_should_DiscardEverything_When_LimitIsZero(t *testing.T) {
	t.Parallel()
	r := NewStderrRing(0)
	n, err := r.Write([]byte("abc"))
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	assert.Empty(t, r.Bytes())
}

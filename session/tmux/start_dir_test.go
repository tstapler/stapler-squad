package tmux

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tmux expands formats in a -c start directory, so a literal "#" has to be doubled.
func TestSizedNewSessionArgs_ShouldPassTheStartDirectoryLiterally(t *testing.T) {
	t.Parallel()
	args := sizedNewSessionArgs("s", "/work/a#b/#{HOME}", nil, "sh")

	i := slices.Index(args, "-c")
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, "/work/a##b/##{HOME}", args[i+1])
}

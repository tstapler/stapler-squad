package mux

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tmux expands formats in a -c start directory, so a literal "#" is doubled.
func TestNewSessionArgs_ShouldPassTheStartDirectoryLiterally(t *testing.T) {
	t.Parallel()
	args := newSessionArgs("s", "/work/a#b/#{HOME}", "claude")

	i := slices.Index(args, "-c")
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, "/work/a##b/##{HOME}", args[i+1])
	assert.Equal(t, "claude", args[len(args)-1])
}

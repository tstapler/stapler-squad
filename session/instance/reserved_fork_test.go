package instance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// A fork is a new session the user made: it keeps the user's tags, not the server's role markers.
func TestForkFromCheckpoint_should_DropReservedTags(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	inst := NewWithData(fields.Data{Title: "fork-reserved-source", Tags: []string{tagging.TagBacklogWork, "backlog:triage", "mine"}})
	inst.started().Store(true)
	cp, err := inst.CreateCheckpoint("before-fork", 0)
	require.NoError(t, err)

	forked, err := inst.ForkFromCheckpoint(cp.ID, "fork-reserved-copy", t.TempDir())
	require.NoError(t, err)

	assert.Equal(t, []string{"mine"}, forked.GetTags())
	assert.False(t, forked.RunsUnattended())
}

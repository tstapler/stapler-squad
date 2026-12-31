package pipeline

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
)

// The test config dir is not ~/.stapler-squad, like a named or workspace instance.
func TestPlanArtifactsDirAllowed_should_AcceptTriageOutput_When_ConfigDirIsNotTheDefault(t *testing.T) {
	t.Parallel()
	dir, err := (&config.Config{}).TriageArtifactDirOrDefault()
	require.NoError(t, err)

	assert.True(t, PlanArtifactsDirAllowed(filepath.Join(dir, "item"), ""))
	assert.False(t, PlanArtifactsDirAllowed(filepath.Join(filepath.Dir(dir), "elsewhere"), ""))
}

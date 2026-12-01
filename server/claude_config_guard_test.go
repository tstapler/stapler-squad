package server

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/server/middleware"
)

func TestUpdateClaudeConfig_ShouldTakeTheRebindingProfile(t *testing.T) {
	t.Parallel()
	profile, ok := guardedProcedures["/api"+sessionv1connect.SessionServiceUpdateClaudeConfigProcedure]
	assert.True(t, ok, "UpdateClaudeConfig must be in guardedProcedures")
	assert.Equal(t, middleware.ProfileRebinding, profile)
}

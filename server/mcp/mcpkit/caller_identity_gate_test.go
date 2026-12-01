package mcpkit

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIdentityGatedTools_should_BeExactlyTheWakeToolsPlusOwnerActionAndReportPRCreated(t *testing.T) {
	t.Parallel()
	assert.ElementsMatch(t, []string{ToolScheduleWake, ToolListWakes, ToolCancelWake, ToolRequestHelp, ToolAnswerHelp, ToolRequestOwnerAction, ToolReportPRCreated}, slices.Collect(maps.Keys(identityGatedTools)))
	hidden := []CallerRole{RoleTriage, RoleReview, RoleDiagnose}
	for tool, allowed := range identityGatedTools {
		assert.Contains(t, allowed, RoleWork, "%s: work sessions may use every gated tool", tool)
		for _, role := range hidden {
			want := tool == ToolRequestHelp || tool == ToolListWakes
			assert.Equal(t, want, slices.Contains(allowed, role), "%s for %s", tool, role)
		}
	}
}

package guidance

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestToProto_should_NotFlagArchivedAsker_When_RowIsItemScopeAgentRequest(t *testing.T) {
	t.Parallel()
	s := &GuidanceRequestService{}
	s.SetDeliveryProbes(DeliveryProbes{SessionArchived: func(string) bool { return true }})
	row := domain.GuidanceRequestData{Source: domain.QuestionSourceAgentMCP, AskerSessionUUID: "asker"}

	row.Scope = domain.RequestScopeBacklogItem
	assert.False(t, s.toProto(&row).SessionArchived)

	row.Scope = domain.RequestScopeSession
	assert.True(t, s.toProto(&row).SessionArchived)
}

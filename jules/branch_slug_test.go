package jules

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSuggestBranchName_should_PrefixAndTruncateItemID_When_Called(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]GitHubBranchRef{
		"bl_01M9Q70QNMS0PF1J2A57Q9GFZK":        "jules/01M9Q70QNMS0",
		"51f5bda2-b7d3-4649-9f0d-fd78592b7f66": "jules/51f5bda2-b7d",
		"short":                                "jules/short",
	} {
		assert.Equal(t, want, SuggestBranchName(id), id)
	}
}

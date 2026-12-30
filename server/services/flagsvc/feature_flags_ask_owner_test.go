package flagsvc

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/config"
)

func TestAskOwnerFlag_should_BeRegisteredDefaultOffWithStages_When_RegistryIsBuilt(t *testing.T) {
	t.Parallel()
	reg := testFlagRegistry()
	assert.False(t, reg.Default(config.AskOwnerFlag))
	assert.False(t, FlagReader{reg}.Enabled(&config.Config{}, config.AskOwnerFlag))
	var found bool
	for _, spec := range CoreFlagSpecs() {
		if spec.Name == config.AskOwnerFlag {
			found = true
			assert.Equal(t, config.AskOwnerScopes(), spec.Scopes)
		}
	}
	assert.True(t, found)
	assert.True(t, NotificationActionsFlagAuditPolicies()[config.AskOwnerFlag].Loosening(true))
}

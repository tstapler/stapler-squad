package remotespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSSHConfigAlias_should_RejectLeadingDashAndEquals_When_OptionShaped(t *testing.T) {
	t.Parallel()
	_, err := NewSSHConfigAlias("-oProxyCommand=x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `must not start with "-"`)

	_, err = NewSSHConfigAlias("a=b")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"="`)

	for _, bad := range []string{"", "a b", "a*", "a/b", "a\nb"} {
		_, err := NewSSHConfigAlias(bad)
		assert.Error(t, err, bad)
	}
	got, err := NewSSHConfigAlias("prod-box.1")
	require.NoError(t, err)
	assert.Equal(t, "prod-box.1", got.String())
}

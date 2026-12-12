package remotespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCapabilities_should_ListOnlyCommandBaseAndTarget_When_KindIsCommand(t *testing.T) {
	t.Parallel()
	c, ok := Capabilities(KindCommand)
	require.True(t, ok)
	// env_passthrough is also accepted (ADR-002 item 4); host, user, alias and identity_ref are not.
	assert.ElementsMatch(t, []Field{FieldCommand, FieldTarget, FieldBasePath, FieldEnvPassthrough}, c.AllowedFields)
	assert.True(t, c.CommandBearing)
	assert.False(t, c.RequiresHostKeyTrust)
	assert.True(t, c.RequiresDoubleDash)
	assert.Equal(t, SpawnAlways, c.SpawnsProcess)
	assert.Equal(t, "ssh_command_remotes", c.FlagName)
	assert.True(t, c.PathConditional)
	assert.False(t, AllowsField(KindCommand, FieldHost))
}

func TestCapabilities_should_DescribeEveryKind_When_TableRead(t *testing.T) {
	t.Parallel()
	for _, k := range Kinds() {
		_, ok := Capabilities(k)
		assert.True(t, ok, string(k))
	}
	ssh, _ := Capabilities("")
	assert.Equal(t, SpawnNever, ssh.SpawnsProcess)
	assert.True(t, ssh.SupportsDraftTest)
	assert.False(t, ssh.CommandBearing)
	assert.False(t, ssh.PathConditional)
	assert.Empty(t, ssh.FlagName)

	stdio, _ := Capabilities(KindStdio)
	assert.True(t, stdio.RequiresHostKeyTrust)
	assert.False(t, stdio.RequiresDoubleDash)
	assert.False(t, stdio.SupportsDraftTest)

	sc, _ := Capabilities(KindSSHConfig)
	assert.Equal(t, SpawnPerRemote, sc.SpawnsProcess)
	assert.Equal(t, "ssh_config_remotes", sc.FlagName)

	_, ok := Capabilities("bogus")
	assert.False(t, ok)
}

func TestCapabilities_should_ReturnCopyOfFields_When_CallerMutatesResult(t *testing.T) {
	t.Parallel()
	c, _ := Capabilities(KindStdio)
	c.AllowedFields[0] = FieldHost
	again, _ := Capabilities(KindStdio)
	assert.Equal(t, FieldCommand, again.AllowedFields[0])
}

func TestParseKind_should_DefaultEmptyToSSHAndRejectUnknown_When_Parsed(t *testing.T) {
	t.Parallel()
	k, err := ParseKind("")
	require.NoError(t, err)
	assert.Equal(t, KindSSH, k)
	k, err = ParseKind("command")
	require.NoError(t, err)
	assert.Equal(t, KindCommand, k)
	_, err = ParseKind("bogus")
	assert.Error(t, err)
}

func TestValidate_should_RejectEnvPassthroughValue_When_NameFailsGrammar(t *testing.T) {
	t.Parallel()
	assert.NoError(t, ValidateEnvPassthrough([]string{"HTTPS_PROXY", "_X1"}))
	for _, bad := range []string{"TOKEN=abc", "", "1ABC", "A B", "A-B"} {
		assert.Error(t, ValidateEnvPassthrough([]string{"OK", bad}), bad)
	}
}

func TestCapabilities_should_AllowIdentityFileOnlyForStdioAndSSHConfig(t *testing.T) {
	t.Parallel()
	assert.True(t, AllowsField(KindStdio, FieldIdentityFile))
	assert.True(t, AllowsField(KindSSHConfig, FieldIdentityFile))
	assert.False(t, AllowsField(KindSSH, FieldIdentityFile))
	assert.False(t, AllowsField(KindCommand, FieldIdentityFile))
}

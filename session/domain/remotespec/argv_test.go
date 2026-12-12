package remotespec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpand_should_ReturnWholeElements_When_TargetPlaceholderInArgv(t *testing.T) {
	t.Parallel()
	target, err := NewTargetName("dev-1")
	require.NoError(t, err)
	got, err := CommandArgv{"/opt/<wrapper>", "ssh", "{target}", "--"}.Expand(target, "r1")
	require.NoError(t, err)
	assert.Equal(t, []string{"/opt/<wrapper>", "ssh", "dev-1", "--"}, got)

	got, err = CommandArgv{"/opt/w", "--name", "{name}"}.Expand(target, "r1")
	require.NoError(t, err)
	assert.Equal(t, []string{"/opt/w", "--name", "r1"}, got)

	_, err = CommandArgv{"/opt/w", "{target}"}.Expand("-oProxyCommand=x", "r1")
	assert.Error(t, err, "a hand-built TargetName is re-checked")
	_, err = CommandArgv{"/opt/w", "{name}"}.Expand(target, "a b")
	assert.Error(t, err)
}

func TestNewTargetName_should_RejectLeadingDashSpaceNewlineNulAndDotDotSegment_When_Invalid(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"-oProxyCommand=x", `must not start with "-"`},
		{"a b", "invalid characters"},
		{"a\nb", "invalid characters"},
		{"a\x00b", "invalid characters"},
		{"a/../b", `".." path segment`},
		{"", "empty"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			_, err := NewTargetName(tc.in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	for _, ok := range []string{"owner/ws", "dev-1", "a.b@c:d"} {
		got, err := NewTargetName(ok)
		require.NoError(t, err, ok)
		assert.Equal(t, ok, got.String())
	}
}

func TestValidate_should_RejectUnknownPlaceholderUnbalancedBraceAndMissingDoubleDash_When_KindCommandSaved(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		argv CommandArgv
		want string
	}{
		{"unknown", CommandArgv{"/opt/w", "{foo}", "--"}, "unknown placeholder {foo}"},
		{"unbalanced open", CommandArgv{"/opt/w", "{target", "--"}, "unbalanced brace"},
		{"unbalanced close", CommandArgv{"/opt/w", "target}", "--"}, "unbalanced brace"},
		{"nested", CommandArgv{"/opt/w", "{{target}}", "--"}, "unbalanced brace"},
		{"missing dash", CommandArgv{"/opt/w", "ssh", "{target}"}, `missing "--" before remote command`},
		{"embedded", CommandArgv{"/opt/w", "x{target}", "--"}, "must be a whole element"},
		{"embedded unknown", CommandArgv{"/opt/w", "x{foo}", "--"}, "unknown placeholder {foo}"},
		{"placeholder binary", CommandArgv{"{target}", "--"}, "literal path"},
		{"empty", CommandArgv{}, "empty"},
		{"empty binary", CommandArgv{"", "--"}, "empty"},
		{"nul", CommandArgv{"/opt/w", "a\x00b", "--"}, "NUL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.argv.Validate(KindCommand)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	assert.NoError(t, CommandArgv{"/opt/<wrapper>", "ssh", "{target}", "--"}.Validate(KindCommand))
	assert.NoError(t, CommandArgv{"/opt/w", "{name}", "{target}", "--"}.Validate(KindCommand))
}

func TestValidate_should_AcceptStdioArgvWithAndWithoutDoubleDash_When_KindStdio(t *testing.T) {
	t.Parallel()
	assert.NoError(t, CommandArgv{"/opt/<wrapper>", "ssh", "--stdio", "{target}"}.Validate(KindStdio))
	assert.NoError(t, CommandArgv{"/opt/<wrapper>", "ssh", "--", "{target}"}.Validate(KindStdio))
}

func TestValidate_should_RejectKindWithoutCommandField_When_KindIsSSHOrUnknown(t *testing.T) {
	t.Parallel()
	for _, k := range []RemoteKind{KindSSH, KindSSHConfig, "bogus"} {
		assert.Error(t, CommandArgv{"/opt/w", "--"}.Validate(k), string(k))
	}
}

func TestValidateRemoteName_should_RejectWhitespaceAndHostPatternChars_When_Invalid(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "a b", "a*", "a,b", "a|b", "a!b", "a?b"} {
		assert.Error(t, ValidateRemoteName(bad), bad)
	}
	assert.NoError(t, ValidateRemoteName("dev-1.box_2"))
}

func TestValidateRemoteName_should_RejectOptionLookalikesAndDotNames_When_SubstitutedAsArgv(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"-n", "--help", "-", ".", ".."} {
		assert.Error(t, ValidateRemoteName(bad), bad)
		_, err := CommandArgv{"/bin/w", "{name}"}.Expand("t", bad)
		assert.Error(t, err, bad)
	}
	assert.NoError(t, ValidateRemoteName("a-b"))
	assert.NoError(t, ValidateRemoteName(".hidden"))
}

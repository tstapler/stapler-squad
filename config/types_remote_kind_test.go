package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func commandRemote() RemoteConfig {
	return RemoteConfig{Name: "dev-1", Kind: "command", Command: []string{"/opt/wrap", "ssh", "{target}", "--"}, Target: "dev-1", BasePath: "/home/u/code"}
}

func TestRemoteConfigValidate_should_RejectHost_When_KindCommand(t *testing.T) {
	t.Parallel()
	rc := commandRemote()
	rc.Host = "x"
	assert.EqualError(t, rc.Validate(), "host is not used by kind command")
}

func TestRemoteConfigValidate_should_RejectCommand_When_KindSSH(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"ssh", ""} {
		rc := RemoteConfig{Name: "a", Kind: kind, Host: "h", User: "u", BasePath: "/b", Command: []string{"/x"}}
		wantKind := kind
		if wantKind == "" {
			wantKind = "ssh"
		}
		assert.EqualError(t, rc.Validate(), "command is not valid for kind "+wantKind)
	}
}

func TestRemoteConfigValidate_should_RejectName_When_CommandBearingNameHasWildcardSpaceOrExceeds64(t *testing.T) {
	t.Parallel()
	bad := []string{"dev*", "a b", strings.Repeat("a", 65), ""}
	for _, kind := range []string{"stdio", "command", "sshconfig"} {
		for _, name := range bad {
			rc := commandRemote()
			rc.Kind, rc.Name = kind, name
			if kind == "sshconfig" {
				rc.Command, rc.Target, rc.Alias = nil, "", "dev"
			}
			err := rc.Validate()
			require.Error(t, err, "%s %q", kind, name)
			assert.Contains(t, err.Error(), `^[A-Za-z0-9._-]{1,64}$`)
		}
	}
	// A direct ssh remote keeps today's rules.
	direct := RemoteConfig{Name: "dev*", Host: "h", User: "u", BasePath: "/b"}
	assert.NoError(t, direct.Validate())
}

func TestRemoteConfigValidate_should_AcceptEachKind_When_FieldsMatchTable(t *testing.T) {
	t.Parallel()
	stdio := commandRemote()
	stdio.Kind = "stdio"
	stdio.Command = []string{"/opt/wrap", "ssh", "--stdio", "{target}"}
	sshcfg := RemoteConfig{Name: "c", Kind: "sshconfig", Alias: "dev", BasePath: "/b"}
	direct := RemoteConfig{Name: "d", Host: "h", User: "u", BasePath: "/b", IdentityRef: "d"}
	cmd := commandRemote()
	cmd.EnvPassthrough = []string{"AWS_PROFILE"}
	for _, rc := range []RemoteConfig{stdio, sshcfg, direct, cmd} {
		assert.NoError(t, rc.Validate(), rc.Kind)
	}
}

func TestRemoteConfigValidate_should_RejectUnknownKindAndForeignFields_When_Saved(t *testing.T) {
	t.Parallel()
	rc := commandRemote()
	rc.Kind = "telnet"
	assert.ErrorContains(t, rc.Validate(), "unknown remote kind")

	cases := map[string]func(*RemoteConfig){
		"alias is not valid for kind command":         func(r *RemoteConfig) { r.Alias = "x" },
		"user is not used by kind command":            func(r *RemoteConfig) { r.User = "u" },
		"identity_ref is not used by kind command":    func(r *RemoteConfig) { r.IdentityRef = "i" },
		"identity_file is not valid for kind command": func(r *RemoteConfig) { r.IdentityFile = "/k" },
	}
	for want, mut := range cases {
		r := commandRemote()
		mut(&r)
		assert.EqualError(t, r.Validate(), want)
	}
	ssh := RemoteConfig{Name: "a", Host: "h", User: "u", BasePath: "/b", EnvPassthrough: []string{"X"}}
	assert.EqualError(t, ssh.Validate(), "env_passthrough is not valid for kind ssh")
	sc := RemoteConfig{Name: "a", Kind: "sshconfig", Alias: "d", BasePath: "/b", Host: "h"}
	assert.EqualError(t, sc.Validate(), "host is not used by kind sshconfig")
}

func TestRemoteConfigValidate_should_RejectBadGrammar_When_ArgvTargetAliasOrEnvInvalid(t *testing.T) {
	t.Parallel()
	noDash := commandRemote()
	noDash.Command = []string{"/opt/wrap", "ssh", "{target}"}
	assert.ErrorContains(t, noDash.Validate(), `missing "--"`)

	badTarget := commandRemote()
	badTarget.Target = "-oProxyCommand=x"
	assert.ErrorContains(t, badTarget.Validate(), "target name")

	noTarget := commandRemote()
	noTarget.Target = ""
	assert.EqualError(t, noTarget.Validate(), "target is required when command uses {target}")

	badEnv := commandRemote()
	badEnv.EnvPassthrough = []string{"A=secret"}
	assert.ErrorContains(t, badEnv.Validate(), "values are never stored")

	badAlias := RemoteConfig{Name: "a", Kind: "sshconfig", Alias: "-oFoo", BasePath: "/b"}
	assert.ErrorContains(t, badAlias.Validate(), "ssh config alias")

	noBase := commandRemote()
	noBase.BasePath = ""
	assert.EqualError(t, noBase.Validate(), "base_path is required")
}

func TestRemoteConfig_should_LoadAsSSH_When_JSONHasNoKind(t *testing.T) {
	t.Parallel()
	var rc RemoteConfig
	require.NoError(t, json.Unmarshal([]byte(`{"name":"a","host":"h","user":"u","base_path":"/b","identity_ref":"a"}`), &rc))
	kind, err := rc.RemoteKind()
	require.NoError(t, err)
	assert.Equal(t, "ssh", string(kind))
	assert.NoError(t, rc.Validate())
	out, err := json.Marshal(rc)
	require.NoError(t, err)
	assert.NotContains(t, string(out), `"kind"`)
	assert.NotContains(t, string(out), `"command"`)
}

func TestRemoteConfigValidate_should_AcceptIdentityFile_When_KindStdio(t *testing.T) {
	t.Parallel()
	rc := RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/opt/wrap", "ssh", "--stdio", "{target}"}, Target: "dev-1", BasePath: "/b", IdentityFile: "/home/u/.ssh/id"}
	assert.NoError(t, rc.Validate())
	direct := RemoteConfig{Name: "a", Host: "h", User: "u", BasePath: "/b", IdentityFile: "/k"}
	assert.EqualError(t, direct.Validate(), "identity_file is not valid for kind ssh")
}

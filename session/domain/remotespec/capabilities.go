package remotespec

import (
	"fmt"
	"regexp"
)

// Field names a RemoteConfig field a kind accepts.
type Field string

const (
	FieldHost           Field = "host"
	FieldUser           Field = "user"
	FieldBasePath       Field = "base_path"
	FieldIdentityRef    Field = "identity_ref"
	FieldCommand        Field = "command"
	FieldTarget         Field = "target"
	FieldAlias          Field = "alias"
	FieldEnvPassthrough Field = "env_passthrough"
	// FieldIdentityFile is read from config.json only (never a request or proto field).
	FieldIdentityFile Field = "identity_file"
)

// SpawnMode says whether probing a remote of a kind starts a local process.
type SpawnMode int

const (
	// SpawnNever: the kind connects in-process (direct SSH).
	SpawnNever SpawnMode = iota
	// SpawnAlways: the kind always starts a wrapper (stdio, command).
	SpawnAlways
	// SpawnPerRemote: decided per remote after resolution (sshconfig: only an alias with a proxy command).
	SpawnPerRemote
)

// KindCapabilities is one row of the capability table; the table is the only
// source of per-kind behavior (factories carry none).
type KindCapabilities struct {
	AllowedFields        []Field
	RequiresHostKeyTrust bool
	CommandBearing       bool
	SpawnsProcess        SpawnMode
	SupportsDraftTest    bool
	// RequiresDoubleDash: the argv needs a literal "--" before the remote command.
	RequiresDoubleDash bool
	// FlagName is the feature flag gating the kind; empty means ungated.
	FlagName string
	// PathConditional marks kinds whose availability depends on the transport spike's selected path.
	PathConditional bool
}

func (c KindCapabilities) hasField(f Field) bool {
	for _, a := range c.AllowedFields {
		if a == f {
			return true
		}
	}
	return false
}

var capabilityTable = map[RemoteKind]KindCapabilities{
	KindSSH: {
		AllowedFields:     []Field{FieldHost, FieldUser, FieldBasePath, FieldIdentityRef},
		SpawnsProcess:     SpawnNever,
		SupportsDraftTest: true,
	},
	KindStdio: {
		AllowedFields:        []Field{FieldCommand, FieldTarget, FieldBasePath, FieldEnvPassthrough, FieldIdentityFile},
		RequiresHostKeyTrust: true,
		CommandBearing:       true,
		SpawnsProcess:        SpawnAlways,
		FlagName:             "ssh_command_remotes",
		PathConditional:      true,
	},
	KindCommand: {
		AllowedFields:      []Field{FieldCommand, FieldTarget, FieldBasePath, FieldEnvPassthrough},
		CommandBearing:     true,
		SpawnsProcess:      SpawnAlways,
		RequiresDoubleDash: true,
		FlagName:           "ssh_command_remotes",
		PathConditional:    true,
	},
	KindSSHConfig: {
		AllowedFields:        []Field{FieldAlias, FieldBasePath, FieldIdentityFile},
		RequiresHostKeyTrust: true,
		CommandBearing:       true,
		SpawnsProcess:        SpawnPerRemote,
		FlagName:             "ssh_config_remotes",
		PathConditional:      true,
	},
}

// Capabilities returns the table row for kind; the empty kind is KindSSH. The
// second result is false for an unknown kind. The returned AllowedFields slice
// is a copy.
func Capabilities(kind RemoteKind) (KindCapabilities, bool) {
	if kind == "" {
		kind = KindSSH
	}
	c, ok := capabilityTable[kind]
	if !ok {
		return KindCapabilities{}, false
	}
	c.AllowedFields = append([]Field(nil), c.AllowedFields...)
	return c, true
}

// AllowsField reports whether kind accepts f.
func AllowsField(kind RemoteKind, f Field) bool {
	c, ok := Capabilities(kind)
	return ok && c.hasField(f)
}

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// ValidateEnvPassthrough checks that every entry is a bare variable name; a
// "NAME=value" entry is rejected so no value is ever stored.
func ValidateEnvPassthrough(names []string) error {
	for _, n := range names {
		if !envNamePattern.MatchString(n) {
			return fmt.Errorf("env_passthrough entry %q is not a variable name (values are never stored)", n)
		}
	}
	return nil
}

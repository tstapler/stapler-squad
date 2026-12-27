package config

import (
	"errors"
	"fmt"
	"slices"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// RemoteKind returns the parsed kind of rc; the empty kind is ssh.
func (rc *RemoteConfig) RemoteKind() (remotespec.RemoteKind, error) {
	return remotespec.ParseKind(rc.Kind)
}

// isDirectField reports whether f describes a direct connection; the rest are command-bearing.
func isDirectField(f remotespec.Field) bool {
	return f == remotespec.FieldHost || f == remotespec.FieldUser || f == remotespec.FieldIdentityRef
}

// setFields lists the optional fields rc carries, in a stable order.
func (rc *RemoteConfig) setFields() []remotespec.Field {
	present := []struct {
		field remotespec.Field
		set   bool
	}{
		{remotespec.FieldHost, rc.Host != ""},
		{remotespec.FieldUser, rc.User != ""},
		{remotespec.FieldIdentityRef, rc.IdentityRef != ""},
		{remotespec.FieldCommand, len(rc.Command) > 0},
		{remotespec.FieldTarget, rc.Target != ""},
		{remotespec.FieldAlias, rc.Alias != ""},
		{remotespec.FieldEnvPassthrough, len(rc.EnvPassthrough) > 0},
		{remotespec.FieldIdentityFile, rc.IdentityFile != ""},
	}
	var out []remotespec.Field
	for _, p := range present {
		if p.set {
			out = append(out, p.field)
		}
	}
	return out
}

// Validate checks rc against the remotespec table for its kind: unknown kind, a field the kind does
// not take, the name charset for command-bearing kinds, and the grammar of command, target, alias and
// env_passthrough. It never reads the filesystem. A direct ssh remote keeps its historical rules (its
// required fields are checked by the ssh factory).
func (rc *RemoteConfig) Validate() error {
	kind, err := rc.RemoteKind()
	if err != nil {
		return err
	}
	caps, _ := remotespec.Capabilities(kind)
	for _, f := range rc.setFields() {
		if remotespec.AllowsField(kind, f) {
			continue
		}
		if isDirectField(f) {
			return fmt.Errorf("%s is not used by kind %s", f, kind)
		}
		return fmt.Errorf("%s is not valid for kind %s", f, kind)
	}
	if !caps.CommandBearing {
		return nil
	}
	return rc.validateCommandBearing(kind)
}

func (rc *RemoteConfig) validateCommandBearing(kind remotespec.RemoteKind) error {
	if err := remotespec.ValidateRemoteName(rc.Name); err != nil {
		return err
	}
	if rc.BasePath == "" {
		return errors.New("base_path is required")
	}
	if remotespec.AllowsField(kind, remotespec.FieldAlias) {
		if _, err := remotespec.NewSSHConfigAlias(rc.Alias); err != nil {
			return err
		}
	}
	if remotespec.AllowsField(kind, remotespec.FieldCommand) {
		if err := rc.validateCommand(kind); err != nil {
			return err
		}
	}
	return remotespec.ValidateEnvPassthrough(rc.EnvPassthrough)
}

func (rc *RemoteConfig) validateCommand(kind remotespec.RemoteKind) error {
	if err := remotespec.CommandArgv(rc.Command).Validate(kind); err != nil {
		return err
	}
	if rc.Target == "" {
		if slices.Contains(rc.Command, "{target}") {
			return errors.New("target is required when command uses {target}")
		}
		return nil
	}
	_, err := remotespec.NewTargetName(rc.Target)
	return err
}

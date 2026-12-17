package remote

import (
	"os/exec"
	"path/filepath"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// remoteConfigToProto converts a config.RemoteConfig to its RPC transport shape, splitting a
// non-default port back out of Host so the frontend never parses "host:port" itself. It copies
// fields and never branches on kind. When redact is set the executable parts (command, its
// resolved binary and the env names it receives) are withheld and command_redacted marks it; a
// command-bearing kind is then reduced to kind and name (ADR-002 item 8).
func remoteConfigToProto(remote *config.RemoteConfig, redact bool) *sessionv1.RemoteConfigProto {
	kind := remoteregistry.KindOf(remote)
	if row, ok := remotespec.Capabilities(kind); redact && ok && row.CommandBearing {
		return &sessionv1.RemoteConfigProto{
			Name:            remote.Name,
			Kind:            string(kind),
			CommandRedacted: len(remote.Command) > 0,
			Capabilities:    capabilitiesToProto(kind),
		}
	}
	host, port := splitHostPort(remote.Host)
	out := &sessionv1.RemoteConfigProto{
		Name:         remote.Name,
		Host:         host,
		User:         remote.User,
		Port:         port,
		BasePath:     remote.BasePath,
		HasIdentity:  remote.IdentityRef != "",
		Kind:         string(kind),
		Target:       remote.Target,
		Alias:        remote.Alias,
		Capabilities: capabilitiesToProto(kind),
	}
	if redact {
		out.CommandRedacted = len(remote.Command) > 0
		return out
	}
	out.Command = append([]string(nil), remote.Command...)
	out.EnvPassthrough = append([]string(nil), remote.EnvPassthrough...)
	out.ResolvedBinary = resolveBinary(remote.Command)
	return out
}

// capabilitiesToProto mirrors the remotespec table row; nil for a kind with no row. A kind whose
// SpawnsProcess is per remote reports false until the remote's resolution is known.
func capabilitiesToProto(kind remotespec.RemoteKind) *sessionv1.RemoteCapabilities {
	caps, ok := remotespec.Capabilities(kind)
	if !ok {
		return nil
	}
	fields := make([]string, len(caps.AllowedFields))
	for i, f := range caps.AllowedFields {
		fields[i] = string(f)
	}
	return &sessionv1.RemoteCapabilities{
		RequiresHostKeyTrust: caps.RequiresHostKeyTrust,
		CommandBearing:       caps.CommandBearing,
		SpawnsProcess:        caps.SpawnsProcess == remotespec.SpawnAlways,
		SupportsDraftTest:    caps.SupportsDraftTest,
		FlagName:             caps.FlagName,
		PathConditional:      caps.PathConditional,
		AllowedFields:        fields,
	}
}

// resolveBinary names the file argv[0] runs, for display only; empty when it cannot be found.
func resolveBinary(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	if filepath.IsAbs(argv[0]) {
		return argv[0]
	}
	if p, err := exec.LookPath(argv[0]); err == nil {
		return p
	}
	return ""
}

// remoteFromCreateRequest builds the candidate RemoteConfig a CreateRemote carries. The identity
// reference is set only for kinds whose table row takes one.
func remoteFromCreateRequest(msg *sessionv1.CreateRemoteRequest) config.RemoteConfig {
	rc := config.RemoteConfig{
		Name: msg.Name, Kind: msg.Kind, Host: hostWithPortIfSet(msg.Host, msg.Port), User: msg.User, BasePath: msg.BasePath,
		Command: msg.Command, Target: msg.Target, Alias: msg.Alias, EnvPassthrough: msg.EnvPassthrough,
	}
	if remotespec.AllowsField(remoteregistry.KindOf(&rc), remotespec.FieldIdentityRef) {
		rc.IdentityRef = msg.Name
	}
	return rc
}

// hostWithPortIfSet leaves an empty host empty so a kind with no host never gains a ":port" suffix.
func hostWithPortIfSet(host string, port int32) string {
	if host == "" {
		return ""
	}
	return hostWithPort(host, port)
}

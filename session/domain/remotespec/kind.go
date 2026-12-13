// Package remotespec holds the stdlib-only value types for SSH remotes whose
// connection is opened by something other than the built-in dialer: the remote
// kind, operator-supplied argv with its placeholder grammar, target and alias
// names, the per-kind capability table and the probe report. Both config and
// cmdtransport import it; it imports nothing from this repository.
package remotespec

import "fmt"

// RemoteKind selects how a remote's connection is opened.
type RemoteKind string

const (
	// KindSSH is a direct host/user/identity connection (the historical default).
	KindSSH RemoteKind = "ssh"
	// KindStdio runs a wrapper that speaks the SSH protocol on stdio; the app still pins the host key.
	KindStdio RemoteKind = "stdio"
	// KindCommand runs every remote command through a wrapper (`<wrapper> ... {target} -- cmd`).
	KindCommand RemoteKind = "command"
	// KindSSHConfig resolves an alias through ssh_config.
	KindSSHConfig RemoteKind = "sshconfig"
)

// ParseKind maps the stored string to a RemoteKind; empty means KindSSH.
func ParseKind(s string) (RemoteKind, error) {
	if s == "" {
		return KindSSH, nil
	}
	k := RemoteKind(s)
	if _, ok := capabilityTable[k]; !ok {
		return "", fmt.Errorf("unknown remote kind %q", s)
	}
	return k, nil
}

// Kinds returns every known kind in a stable order.
func Kinds() []RemoteKind {
	return []RemoteKind{KindSSH, KindStdio, KindCommand, KindSSHConfig}
}

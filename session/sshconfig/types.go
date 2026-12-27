// Package sshconfig resolves an ssh_config Host alias by running `ssh -G`, after a pre-scan of the
// operator's config files that refuses anything which would make `ssh -G` execute a command
// (`Match exec`). The alias is hostile input (ADR-005): it must be a validated newtype, must match a
// Host entry, and is only ever passed to ssh after `--`. It imports only remotespec and the stdlib.
package sshconfig

import (
	"errors"
	"fmt"
	"strings"
)

// ResolvedSSHConfig is the supported subset of an `ssh -G` result. Unsupported names every
// connection-changing directive that was set but that this app does not honor, so the UI can warn.
type ResolvedSSHConfig struct {
	Host               string
	Port               int
	User               string
	IdentityFiles      []string
	IdentitiesOnly     bool
	ProxyJump          string
	ProxyCommand       string
	HostKeyAlias       string
	UserKnownHostsFile string
	ServerAliveSeconds int
	// StrictHostKeyChecking is the raw directive value; the app never honors a weaker mode than TOFU.
	StrictHostKeyChecking string
	Unsupported           []string
}

// Proxied reports whether the final hop is reached through another process (ProxyJump or ProxyCommand),
// in which case the dial is `ssh -W` rather than a native TCP connection.
func (r ResolvedSSHConfig) Proxied() bool { return r.ProxyJump != "" || r.ProxyCommand != "" }

// Via names the proxy for a trust prompt: the jump spec, or a generic label for a ProxyCommand,
// whose argv is never shown.
func (r ResolvedSSHConfig) Via() string {
	switch {
	case r.ProxyJump != "":
		return r.ProxyJump
	case r.ProxyCommand != "":
		return "ProxyCommand"
	}
	return ""
}

// HostPort is the final hop's address as ssh would dial it.
func (r ResolvedSSHConfig) HostPort() string { return fmt.Sprintf("%s:%d", r.Host, r.Port) }

// WeakensHostKeyChecking reports whether the config asks for less checking than TOFU enforces.
func (r ResolvedSSHConfig) WeakensHostKeyChecking() bool {
	switch strings.ToLower(r.StrictHostKeyChecking) {
	case "no", "off", "accept-new":
		return true
	}
	return false
}

// BlockedError refuses a config whose resolution would be unsafe or ambiguous.
type BlockedError struct{ Directive string }

func (e *BlockedError) Error() string {
	return fmt.Sprintf("ssh config uses %s, which stapler-squad does not support for alias remotes", e.Directive)
}

var (
	// ErrTimeout is returned when `ssh -G` does not finish in time.
	ErrTimeout = errors.New("ssh -G timed out")
	// ErrSSHNotFound is returned when no ssh binary is on PATH.
	ErrSSHNotFound = errors.New("ssh not found on PATH")
	// ErrAliasNotInConfig is returned for an alias that matches no Host entry; ssh would treat it as a literal hostname.
	ErrAliasNotInConfig = errors.New("alias does not match any Host entry in the ssh config")
)

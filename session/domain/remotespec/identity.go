package remotespec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// HostKeyIdentity is the known-hosts key for a remote whose kind requires host-key trust but has no
// host and port of its own, such as `[stdio.dev-1.invalid]:22`. The reserved ".invalid" TLD cannot
// collide with a direct remote's host. name must already satisfy the command-bearing name grammar
// (no whitespace or known_hosts pattern characters).
func HostKeyIdentity(kind RemoteKind, name string) string {
	return "[" + string(kind) + "." + name + ".invalid]:22"
}

// IdentityBinding digests what a trusted host key vouches for: the remote's kind, target and
// command. A key recorded under one binding must not carry over to a remote that now connects
// somewhere else, whichever way the edit happened.
func IdentityBinding(kind RemoteKind, target string, command []string) string {
	h := sha256.New()
	for _, part := range append([]string{string(kind), target}, command...) {
		fmt.Fprintf(h, "%d:%s;", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

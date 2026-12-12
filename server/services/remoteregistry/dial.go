package remoteregistry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// DefaultRemotePort is the SSH port dialed when remote.Host doesn't already
// specify one. config.RemoteConfig.Host is documented to normally carry no
// port suffix (see its doc comment) -- production remotes always resolve to
// this default -- but RemoteAddr still honors an explicit "host:port" value
// if given, so this isn't a hard restriction, just the common case.
const DefaultRemotePort = "22"

// RemoteAddr returns host as a dialable "host:port" address, defaulting to
// DefaultRemotePort when host doesn't already specify one. Mirrors
// session/sshremote's normalizeHostPort helper (kept as a separate,
// intentionally-duplicated few lines rather than an import: that helper is
// unexported, and this package's callers -- ordinary config.RemoteConfig
// values -- have a different default-behavior story worth documenting
// separately, see DefaultRemotePort above).
func RemoteAddr(host string) string {
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(host, DefaultRemotePort)
}

// DialIdentity is what a dial needs from the keystore and known-hosts pin, resolved together
// from one identity read so the auth methods and the pool fingerprint cannot disagree.
type DialIdentity struct {
	Auth []ssh.AuthMethod
	// Fingerprint digests the identity (kind and bytes) and the trusted host-key pin for the
	// address; a pooled SSH connection is reused only while it is unchanged.
	Fingerprint string
}

// ResolveDialIdentity reads identityRef once. A missing identity is a stable answer (no
// auth); any other keystore failure (a locked keychain, a timeout) is returned as an error,
// never folded into the fingerprint, so a transient failure cannot look like a changed key
// and retire a healthy pooled connection.
func ResolveDialIdentity(ctx context.Context, keyStore *sshremote.KeyStore, knownHosts *sshremote.KnownHostsStore, identityRef, addr string) (DialIdentity, error) {
	sum := sha256.New()
	sum.Write([]byte(identityRef))
	sum.Write([]byte{0})
	var auth []ssh.AuthMethod
	if identityRef != "" && keyStore != nil {
		kind, value, err := keyStore.GetIdentity(ctx, identityRef)
		switch {
		case err == nil:
			fmt.Fprint(sum, kind)
			sum.Write([]byte{0})
			sum.Write(value)
			if kind == sshremote.IdentityKindPrivateKey {
				if signer, perr := ssh.ParsePrivateKey(value); perr == nil {
					auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
				} else {
					log.Warn("stored private key could not be parsed; dialing without it", "identity_ref", identityRef)
				}
			}
		case errors.Is(err, sshremote.ErrIdentityNotFound):
			sum.Write([]byte("none"))
		default:
			return DialIdentity{}, fmt.Errorf("read identity %q: %w", identityRef, err)
		}
	}
	sum.Write([]byte{0})
	if knownHosts != nil {
		sum.Write([]byte(knownHosts.PinFingerprint(addr)))
	}
	return DialIdentity{Auth: auth, Fingerprint: hex.EncodeToString(sum.Sum(nil))}, nil
}

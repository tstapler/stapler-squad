package remoteregistry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// stdioAuth is what a stdio dial can offer. The SSH client always tries "none" first, so an empty
// methods list still authenticates against a server that accepts it.
type stdioAuth struct {
	methods []ssh.AuthMethod
	// fingerprint digests the credential sources, so a pooled connection is not reused across a change.
	fingerprint string
	// skipped names the credential sources that were not offered and why; the probe reports it when
	// authentication fails, so a missing agent is a named cause rather than a silent gap.
	skipped []string
}

// authMethods builds the credential offers for a stdio remote from the server's own environment
// (never the wrapper child's, whose environment is allow-listed): first the SSH agent at
// SSH_AUTH_SOCK, then the operator-named identity file when there is one. An unusable identity file
// is an error naming the path; a missing agent is only a skipped source.
func (f *stdioFactory) authMethods(identityFile string) (a stdioAuth, err error) {
	sum := sha256.New()
	// Named results so the deferred write lands in the returned value, not a copy.
	defer func() {
		if err == nil {
			a.fingerprint = hex.EncodeToString(sum.Sum(nil))
		}
	}()

	if sock, ok := f.lookupEnv("SSH_AUTH_SOCK"); ok && sock != "" {
		sum.Write([]byte("agent\x00" + sock))
		a.methods = append(a.methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) { return agentSigners(sock) }))
	} else {
		a.skipped = append(a.skipped, "SSH agent skipped: SSH_AUTH_SOCK is not set in the server's environment")
	}
	if identityFile != "" {
		signer, err := loadIdentityFile(identityFile)
		if err != nil {
			return stdioAuth{}, err
		}
		sum.Write([]byte("file\x00"))
		sum.Write(signer.PublicKey().Marshal())
		a.methods = append(a.methods, ssh.PublicKeys(signer))
	}
	return a, nil
}

// pathCause drops the *fs.PathError wrapper (which repeats the path) and returns err unchanged otherwise.
func pathCause(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// loadIdentityFile reads an operator-named private key. It refuses a file that is not a regular file,
// is readable by group or others, or is passphrase-protected. Errors name the path and never carry
// the file's contents.
func loadIdentityFile(path string) (ssh.Signer, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("identity file %q: %w", path, pathCause(err))
	}
	switch {
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("identity file %q is not a regular file", path)
	case info.Mode().Perm()&0o077 != 0:
		return nil, fmt.Errorf("identity file %q is readable by group or others; run chmod 600 on it", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("identity file %q: %w", path, pathCause(err))
	}
	signer, err := ssh.ParsePrivateKey(raw)
	var missing *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &missing):
		return nil, fmt.Errorf("identity file %q is passphrase-protected; use an unencrypted key or load it into the SSH agent", path)
	case err != nil:
		return nil, fmt.Errorf("identity file %q is not a usable private key", path)
	}
	return signer, nil
}

// agentSigners lists the agent's keys as signers that each open their own short-lived agent
// connection to sign, so nothing holds the agent socket open for the life of the SSH client.
func agentSigners(sock string) ([]ssh.Signer, error) {
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	keys, err := agent.NewClient(conn).List()
	if err != nil {
		return nil, err
	}
	signers := make([]ssh.Signer, 0, len(keys))
	for _, k := range keys {
		signers = append(signers, &agentSigner{pub: k, sock: sock})
	}
	return signers, nil
}

type agentSigner struct {
	pub  ssh.PublicKey
	sock string
}

var _ ssh.AlgorithmSigner = (*agentSigner)(nil)

func (s *agentSigner) PublicKey() ssh.PublicKey { return s.pub }

func (s *agentSigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	return s.SignWithAlgorithm(rand, data, "")
}

func (s *agentSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	conn, err := net.Dial("unix", s.sock)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	signers, err := agent.NewClient(conn).Signers()
	if err != nil {
		return nil, err
	}
	want := s.pub.Marshal()
	for _, sg := range signers {
		if !bytes.Equal(sg.PublicKey().Marshal(), want) {
			continue
		}
		if as, ok := sg.(ssh.AlgorithmSigner); ok && algorithm != "" {
			return as.SignWithAlgorithm(rand, data, algorithm)
		}
		return sg.Sign(rand, data)
	}
	return nil, errors.New("the SSH agent no longer holds the key")
}

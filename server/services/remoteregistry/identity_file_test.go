package remoteregistry

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
)

func writeKeyFile(t *testing.T, priv ed25519.PrivateKey, mode os.FileMode, passphrase string) string {
	t.Helper()
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "id")
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), 0o600))
	require.NoError(t, os.Chmod(path, mode))
	return path
}

func TestStdioAuth_should_AuthenticateWithIdentityFile_When_AgentUnset(t *testing.T) {
	t.Parallel()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{AcceptKey: signer.PublicKey()}), "relay")
	h.trustServerKey(t)
	h.rc.IdentityFile = writeKeyFile(t, priv, 0o600, "")
	tr, err := h.reg.Transport("dev-1")
	require.NoError(t, err)

	out, err := tr.Runner().Run(ctxT(t), "/", "sh", "-c", "echo via-file")

	require.NoError(t, err)
	assert.Equal(t, "via-file\n", string(out))
}

func TestStdioFactory_should_RejectUnusableIdentityFileNamingPath_When_Validated(t *testing.T) {
	t.Parallel()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	garbage := filepath.Join(t.TempDir(), "garbage")
	require.NoError(t, os.WriteFile(garbage, []byte("TOPSECRET-not-a-key"), 0o600))
	missing := filepath.Join(t.TempDir(), "absent")
	open := writeKeyFile(t, priv, 0o644, "")
	locked := writeKeyFile(t, priv, 0o600, "hunter2")
	dir := t.TempDir()
	f := newStdioFactory(BuiltinDeps{}, nil)

	for name, tc := range map[string]struct{ path, want string }{
		"missing":        {missing, "no such file"},
		"group-readable": {open, "readable by group or others"},
		"passphrase":     {locked, "passphrase-protected"},
		"not a key":      {garbage, "not a usable private key"},
		"directory":      {dir, "not a regular file"},
	} {
		err := f.Validate(&config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/w"}, IdentityFile: tc.path})
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
		assert.Contains(t, err.Error(), tc.path, name+": the error names the path")
		assert.NotContains(t, err.Error(), "TOPSECRET", name+": never the contents")
	}
}

func TestStdioFactory_should_AcceptOwnerOnlyIdentityFile_When_Validated(t *testing.T) {
	t.Parallel()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	f := newStdioFactory(BuiltinDeps{}, nil)

	err = f.Validate(&config.RemoteConfig{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/w"}, IdentityFile: writeKeyFile(t, priv, 0o600, "")})

	require.NoError(t, err)
}

func TestPathCause_should_NotPrintNilVerb_When_ErrorIsNotAPathError(t *testing.T) {
	t.Parallel()
	err := errors.New("boom")
	require.Equal(t, err, pathCause(err))
	missing := filepath.Join(t.TempDir(), "missing")
	_, statErr := os.Stat(missing)
	require.NotContains(t, pathCause(statErr).Error(), missing)
	require.Equal(t, "boom", fmt.Sprintf("%v", pathCause(err)))
}

func TestStdioAuth_should_ChangeFingerprint_When_IdentityFileOrAgentSocketRotates(t *testing.T) {
	t.Parallel()
	_, keyA, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, keyB, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	fileA, fileB := writeKeyFile(t, keyA, 0o600, ""), writeKeyFile(t, keyB, 0o600, "")
	sock := "/tmp/agent-one.sock"
	f := newStdioFactory(BuiltinDeps{}, nil)
	f.lookupEnv = func(k string) (string, bool) { return sock, k == "SSH_AUTH_SOCK" && sock != "" }

	fp := func(file string) string {
		a, err := f.authMethods(file)
		require.NoError(t, err)
		return a.fingerprint
	}
	base := fp(fileA)

	assert.NotEmpty(t, base)
	assert.Equal(t, base, fp(fileA), "same sources give a stable fingerprint")
	assert.NotEqual(t, base, fp(fileB), "rotating identity_file must invalidate the pooled connection")
	sock = "/tmp/agent-two.sock"
	assert.NotEqual(t, base, fp(fileA), "rotating SSH_AUTH_SOCK must invalidate the pooled connection")
}

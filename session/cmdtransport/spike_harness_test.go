package cmdtransport

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

// serveSSHForever answers every connection with "exec ... -> exit-status 7" and returns the
// address plus the host key, so the test can look for the key in the harness output.
func serveSSHForever(t *testing.T) (string, ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var wg sync.WaitGroup
	t.Cleanup(func() { _ = ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				serveExit7(nc, cfg)
			}()
		}
	}()
	return ln.Addr().String(), signer.PublicKey()
}

func serveExit7(nc net.Conn, cfg *ssh.ServerConfig) {
	defer nc.Close()
	sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		ch, chReqs, err := nch.Accept()
		if err != nil {
			return
		}
		go answerExecWithExit7(ch, chReqs)
	}
	_ = sconn.Wait()
}

func answerExecWithExit7(ch ssh.Channel, reqs <-chan *ssh.Request) {
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
		_ = ch.Close()
	}
}

// TestHarnessOutput_should_ContainNoFingerprintOrWorkspaceName_When_RunAgainstFakeStdioServer pins the
// Story 0.1.1 promise: the owner-run spike harness never prints host-key material or the workspace name.
func TestHarnessOutput_should_ContainNoFingerprintOrWorkspaceName_When_RunAgainstFakeStdioServer(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	src := filepath.Join(filepath.Dir(file), "..", "..", "project_plans", "remote-command-transport", "spike", "stdio_probe.go")

	bin := filepath.Join(t.TempDir(), "stdio_probe")
	buildCtx, cancelBuild := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelBuild()
	if out, err := safeexec.CommandContext(buildCtx, "go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Skipf("cannot build the spike harness here: %v\n%s", err, out)
	}

	addr, hostKey := serveSSHForever(t)
	const workspace = "ws-secret-name-7f3a"
	argv := helperArgv(t, "relay", addr, workspace)

	runCtx, cancelRun := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelRun()
	args := append([]string{"-user", "probe", "-warmup-timeout", "10s", "-banner-timeout", "10s", "-op-timeout", "10s",
		"-orphan-settle", "100ms", "-orphan-wait", "100ms", "--"}, argv...)
	cmd := safeexec.CommandContext(runCtx, bin, args...)
	cmd.Env = append(helperEnv(), "PATH=/usr/bin:/bin")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run() // gates may be fail/unmeasured against the fake; the output hygiene is what is under test

	var doc map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &doc), "harness stdout must be one JSON document; stderr: %s", stderr.String())

	blob := hostKey.Marshal()
	sum := sha256.Sum256(blob)
	secrets := []string{
		ssh.FingerprintSHA256(hostKey),
		ssh.FingerprintLegacyMD5(hostKey),
		hex.EncodeToString(sum[:]),
		base64.StdEncoding.EncodeToString(sum[:]),
		base64.RawStdEncoding.EncodeToString(sum[:]),
		base64.StdEncoding.EncodeToString(blob),
		workspace,
	}
	for _, stream := range [][]byte{stdout.Bytes(), stderr.Bytes()} {
		for _, s := range secrets {
			assert.NotContains(t, string(stream), s)
		}
	}
}

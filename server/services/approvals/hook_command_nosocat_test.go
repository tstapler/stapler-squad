package approvals

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	testutil "github.com/tstapler/stapler-squad/testutil/socket"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// pathWithoutSocat returns a PATH directory holding only the tools the hook needs, so
// `command -v socat` fails inside the hook exactly as on a host without socat.
func pathWithoutSocat(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"nc", "timeout", "cat", "sleep", "rm", "sh"} {
		src, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s not on PATH", tool)
		}
		require.NoError(t, os.Symlink(src, filepath.Join(dir, tool)))
	}
	return dir
}

// TestRemoteApprovalHookCommand_should_DeliverViaNc_When_SocatMissing runs the generated hook with
// no socat on PATH and a Go listener-dialer standing in for the relay's direct-streamlocal dial.
func TestRemoteApprovalHookCommand_should_DeliverViaNc_When_SocatMissing(t *testing.T) {
	t.Parallel()
	bin := pathWithoutSocat(t)
	sock := filepath.Join(testutil.ShortTempSocketDir(t), "hook.sock")
	hookCmd := remoteApprovalHookCommand(RemoteHookTarget{SocketPath: sock, BearerToken: "tok"})

	const decision = `{"hookSpecificOutput":{"decision":{"behavior":"allow"}}}`
	gotReq := make(chan string, 1)
	go func() { // the relay side: wait for the hook's listener, send the request back, answer
		var c net.Conn
		wait.RequireEventually(t, func() bool {
			var err error
			c, err = net.Dial("unix", sock)
			return err == nil
		}, 10*time.Second, 20*time.Millisecond, "hook listener never came up")
		defer c.Close()
		var req json.RawMessage
		if err := json.NewDecoder(c).Decode(&req); err == nil {
			gotReq <- string(req)
		}
		_, _ = c.Write([]byte(decision))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := safeexec.CommandContext(ctx, "/bin/sh", "-c", hookCmd)
	cmd.Env = []string{"PATH=" + bin}
	cmd.Stdin = bytes.NewReader([]byte(`{"tool_name":"Bash"}`))
	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	assert.JSONEq(t, decision, string(out))
	select {
	case req := <-gotReq:
		assert.JSONEq(t, `{"token":"tok","request":{"tool_name":"Bash"}}`, req)
	case <-time.After(time.Second):
		t.Fatal("relay stand-in never received the request")
	}
	info, statErr := os.Stat(sock)
	if statErr == nil {
		assert.Zero(t, info.Mode().Perm()&0o077, "socket must not be reachable by other local users")
	}
}

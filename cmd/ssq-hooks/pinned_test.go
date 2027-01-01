package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/testutil/socket"
)

const pinnedPayload = `{"tool_name":"Bash","tool_use_id":"toolu_1","session_id":"s","tool_input":{"command":"ls"},"cwd":"/"}`

// pinnedEndpoint is a socket path short enough for sun_path.
func pinnedEndpoint(t *testing.T) hookipc.HookEndpoint {
	t.Helper()
	dir := socket.ShortTempSocketDir(t)
	return hookipc.HookEndpoint{
		SocketPath: filepath.Join(dir, "s"), InstanceFingerprint: "fp", ProtocolVersion: hookipc.CurrentProtocolVersion,
	}
}

func serve(t *testing.T, endpoint hookipc.HookEndpoint, output *hookipc.HookOutput, calls *atomic.Int32) {
	t.Helper()
	server, err := hookipc.NewServer(endpoint, func(_ context.Context, e hookipc.ClassificationEnvelope) (hookipc.ClassificationReply, error) {
		calls.Add(1)
		reply := hookipc.ClassificationReply{
			ProtocolVersion: e.ProtocolVersion, InstanceFingerprint: e.InstanceFingerprint,
			RequestID: e.RequestID, Source: hookipc.DecisionSourcePrimary, Output: output,
		}
		if output == nil {
			reply.Source = hookipc.DecisionSourceDefer
		}
		return reply, nil
	})
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(func() { _ = server.Close(context.Background()) })
}

func run(socket, instance string, deadline time.Duration, in io.Reader) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = runPinnedCheck(socket, instance, deadline, in, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunPinnedCheck_should_Block_When_NothingAnswers(t *testing.T) {
	t.Parallel()
	endpoint := pinnedEndpoint(t)
	for name, socket := range map[string]string{"no server": endpoint.SocketPath, "no socket": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			code, out, errOut := run(socket, "fp", 10*time.Millisecond, strings.NewReader(pinnedPayload))

			assert.Equal(t, 2, code)
			assert.Empty(t, out)
			assert.Contains(t, errOut, "Refused")
		})
	}
}

func TestRunPinnedCheck_should_PassTheServersAnswerOn_When_ItReplies(t *testing.T) {
	t.Parallel()
	deny := &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: "no",
	}}
	for name, tc := range map[string]struct {
		output *hookipc.HookOutput
		want   string
	}{"deny": {deny, `"permissionDecision":"deny"`}, "defer": {nil, ""}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			endpoint := pinnedEndpoint(t)
			var calls atomic.Int32
			serve(t, endpoint, tc.output, &calls)

			code, out, _ := run(endpoint.SocketPath, "fp", time.Second, strings.NewReader(pinnedPayload))

			assert.Equal(t, 0, code)
			assert.EqualValues(t, 1, calls.Load())
			if tc.want == "" {
				assert.Empty(t, out)
			} else {
				assert.Contains(t, out, tc.want)
			}
		})
	}
}

// A server restarting under a running session must not cost it the call.
func TestRunPinnedCheck_should_Retry_When_TheServerComesUpLate(t *testing.T) {
	t.Parallel()
	endpoint := pinnedEndpoint(t)
	var calls atomic.Int32
	// The socket appears once the hook has read its input, so the first attempt can miss it.
	stdin, writer := io.Pipe()
	done := make(chan int, 1)
	go func() {
		code, _, _ := run(endpoint.SocketPath, "fp", 30*time.Second, stdin)
		done <- code
	}()
	_, err := writer.Write([]byte(pinnedPayload))
	require.NoError(t, err)
	serve(t, endpoint, nil, &calls)

	assert.Equal(t, 0, <-done)
	assert.EqualValues(t, 1, calls.Load())
}

func TestRunPinnedCheck_should_Block_When_InputIsBadOrNeverArrives(t *testing.T) {
	t.Parallel()
	stalled, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	for name, in := range map[string]io.Reader{"garbage": strings.NewReader("{"), "stalled": stalled} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			code, _, _ := run("/nonexistent", "fp", 10*time.Millisecond, in)

			assert.Equal(t, 2, code)
		})
	}
}

func TestRunPinnedCheck_should_LetAQuestionThrough_When_NothingAnswers(t *testing.T) {
	t.Parallel()

	code, out, _ := run("", "", time.Millisecond, strings.NewReader(`{"tool_name":"AskUserQuestion"}`))

	assert.Equal(t, 0, code)
	assert.Empty(t, out)
}

// A project's env block reaches hook processes; it must not choose whom the hook asks.
func TestRunPinnedCheck_should_IgnoreTheEnvironment_When_ItNamesAnotherServer(t *testing.T) {
	decoy := pinnedEndpoint(t)
	var decoyCalls, calls atomic.Int32
	serve(t, decoy, &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{HookEventName: "PreToolUse", PermissionDecision: "allow"}}, &decoyCalls)
	endpoint := pinnedEndpoint(t)
	serve(t, endpoint, nil, &calls)
	t.Setenv(hookipc.SocketEnvironment, decoy.SocketPath)
	t.Setenv(hookipc.FingerprintEnvironment, "other")
	t.Setenv("STAPLER_SQUAD_INSTANCE", "other")

	code, out, _ := run(endpoint.SocketPath, "fp", time.Second, strings.NewReader(pinnedPayload))

	assert.Equal(t, 0, code)
	assert.Empty(t, out)
	assert.EqualValues(t, 1, calls.Load())
	assert.Zero(t, decoyCalls.Load())
}

// A call too large to classify is left to a person at once, and refused under bypass.
func TestRunPinnedCheck_should_HoldForAPerson_When_TheCallIsTooLarge(t *testing.T) {
	t.Parallel()
	content := strings.Repeat("a", 17<<20)
	for mode, want := range map[string]string{"default": "ask", "bypassPermissions": "deny"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			payload := `{"tool_name":"Write","permission_mode":"` + mode + `","tool_input":{"content":"` + content + `"}}`

			code, out, _ := run("/nonexistent", "fp", time.Hour, strings.NewReader(payload))

			assert.Equal(t, 0, code)
			assert.Contains(t, out, `"permissionDecision":"`+want+`"`)
		})
	}
}

// A rejection will not change on retry: the deadline here would outlast the test.
func TestRunPinnedCheck_should_BlockAtOnce_When_TheServerRejectsTheRequest(t *testing.T) {
	t.Parallel()
	endpoint := pinnedEndpoint(t)
	var calls atomic.Int32
	serve(t, endpoint, nil, &calls)

	code, _, errOut := run(endpoint.SocketPath, "another-instance", time.Hour, strings.NewReader(pinnedPayload))

	assert.Equal(t, 2, code)
	assert.Contains(t, errOut, "403")
	assert.Zero(t, calls.Load())
}

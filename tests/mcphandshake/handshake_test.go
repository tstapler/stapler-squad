// Package mcphandshake drives the shipped binary's `--mcp` stdio mode. It sits outside server/ so that on a pull
// request it runs on the `bazel-rest` runner, which already builds //:stapler-squad_plain.
//
// Native run: go test ./tests/mcphandshake (builds the binary; skipped under -short).
package mcphandshake

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/server/mcp"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
)

// binaryEnv names the prebuilt binary Bazel supplies, as a workspace-relative runfiles path.
const binaryEnv = "SSQ_MCP_HANDSHAKE_BINARY"

var handshakeRan bool //nolint:gochecknoglobals // TestMain reads it after the tests run

// TestMain fails a Bazel run in which the handshake never executed (renamed, skipped): a Go test binary with
// nothing to run passes. A --test_filter run is left alone.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && !handshakeRan && os.Getenv("TEST_SRCDIR") != "" && os.Getenv("TESTBRIDGE_TEST_ONLY") == "" {
		fmt.Fprintln(os.Stderr, "FAIL: the MCP handshake did not run")
		code = 1
	}
	os.Exit(code)
}

// realSession is the real *services.SessionService behind mcp.SessionRPC.
type realSession struct{ *services.SessionService }

func (realSession) InjectHooksConfig(rootDir, sessionTitle string, hooks []string) error {
	names := make([]approvals.HookName, len(hooks))
	for i, h := range hooks {
		names[i] = approvals.HookName(h)
	}
	return approvals.InjectHooksConfig(rootDir, sessionTitle, names)
}

func (realSession) RefreshInstanceHookProof(inst *instance.Instance) {
	approvals.RefreshInstanceHookProof(inst)
}

// expectedToolCount registers the tool set the way the --mcp fallback path does (server.RunStdioMCP ->
// mcp.RunServer with nil eventBus and prCache). Registration never calls the instance store, so it is nil.
func expectedToolCount(t *testing.T) int {
	t.Helper()
	storage, err := session.NewStorageWithRepository(session.NewTestEntRepository(t))
	if err != nil {
		t.Fatalf("storage: %v", err)
	}
	svc := services.NewSessionService(storage, nil)
	return len(mcp.NewCore(nil, realSession{svc}, nil, storage, nil, nil, nil, nil, nil).ListTools())
}

func binaryUnderTest(t *testing.T) string {
	t.Helper()
	if rel := os.Getenv(binaryEnv); rel != "" {
		return filepath.Join(os.Getenv("TEST_SRCDIR"), os.Getenv("TEST_WORKSPACE"), rel)
	}
	if os.Getenv("TEST_SRCDIR") != "" {
		t.Fatalf("%s is unset under Bazel", binaryEnv)
	}
	if testing.Short() {
		t.Skip("builds the binary")
	}
	path := filepath.Join(t.TempDir(), "stapler-squad-test")
	// -s -w drops symbol/DWARF tables, which the handshake needs neither of; linking dominates this test.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	build := safeexec.CommandContext(ctx, "go", "build", "-ldflags=-s -w", "-o", path, ".")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return path
}

// TestMCPHandshakeSubprocess verifies that a full MCP handshake (initialize + tools/list) over stdio returns
// exactly the tools NewCore registers in production (I-1.1, I-1.4).
//
// The subprocess gets an isolated config with an unreachable listen_address so it always takes the local
// fallback path (server.RunStdioMCP), matching expectedToolCount. Without this it silently proxies to a real
// stapler-squad HTTP server listening on the default port, with a tool count that depends on that server.
func TestMCPHandshakeSubprocess(t *testing.T) {
	t.Parallel()
	binaryPath := binaryUnderTest(t)
	want := expectedToolCount(t)

	tools := listTools(t, converse(t, binaryPath, isolatedConfigDir(t)))
	if len(tools) != want {
		names := make([]string, len(tools))
		for i, tool := range tools {
			names[i] = tool.(map[string]interface{})["name"].(string)
		}
		t.Errorf("expected %d tools (from NewCore's own registration), got %d: %v", want, len(tools), names)
	}
}

// isolatedConfigDir writes the subprocess's config. feature_flags.backlog must be true: the subprocess gates on
// cfg.GetFeatureFlag("backlog"), which defaults to false, while expectedToolCount passes a nil backlogEnabled.
func isolatedConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configJSON := `{"listen_address": "127.0.0.1:1", "feature_flags": {"backlog": true}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(configJSON), 0o644); err != nil {
		t.Fatalf("write isolated config: %v", err)
	}
	return dir
}

// converse sends initialize and tools/list to `binary --mcp` and returns the JSON responses.
func converse(t *testing.T, binaryPath, testDir string) []map[string]interface{} {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := safeexec.CommandContext(ctx, binaryPath, "--mcp")
	cmd.Env = append(os.Environ(), fmt.Sprintf("STAPLER_SQUAD_TEST_DIR=%s", testDir))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	handshakeRan = true

	initMsg := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`
	listMsg := `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
	if _, err := stdin.Write([]byte(initMsg + "\n" + listMsg + "\n")); err != nil {
		t.Fatalf("write requests: %v", err)
	}
	if err := stdin.Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	var responses []map[string]interface{}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		var msg map[string]interface{}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Errorf("non-JSON line on stdout: %q", line)
			continue
		}
		responses = append(responses, msg)
	}

	return responses
}

func listTools(t *testing.T, responses []map[string]interface{}) []interface{} {
	t.Helper()
	if len(responses) < 2 {
		t.Fatalf("expected >= 2 responses, got %d", len(responses))
	}

	var toolsResp map[string]interface{}
	for _, r := range responses {
		if result, ok := r["result"].(map[string]interface{}); ok {
			if _, hasTools := result["tools"]; hasTools {
				toolsResp = r
			}
		}
	}
	if toolsResp == nil {
		t.Fatal("no tools/list response found")
	}

	tools, ok := toolsResp["result"].(map[string]interface{})["tools"].([]interface{})
	if !ok {
		t.Fatal("tools field is not an array")
	}
	return tools
}

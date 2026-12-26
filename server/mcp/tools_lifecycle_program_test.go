package mcp

import (
	"context"
	"net/url"
	"testing"
	"time"

	"connectrpc.com/connect"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
)

// TestNewCreateSessionLimiter_should_AllowThreePerMinute_When_DrawnRepeatedly
// pins the production default: burst 3, refill 3 per minute. Each bucket is
// its own instance, so tests never share rate-limit state.
func TestNewCreateSessionLimiter_should_AllowThreePerMinute_When_DrawnRepeatedly(t *testing.T) {
	t.Parallel()
	tb := newCreateSessionLimiter()
	clock := time.Unix(1_000_000, 0)
	tb.now = func() time.Time { return clock }

	for i := 0; i < 3; i++ {
		assert.True(t, tb.allow("global"), "burst draw %d", i)
	}
	assert.False(t, tb.allow("global"), "4th draw within the minute must be refused")

	clock = clock.Add(19 * time.Second)
	assert.False(t, tb.allow("global"), "less than one token (20s) refilled")
	clock = clock.Add(2 * time.Second)
	assert.True(t, tb.allow("global"), "one token refilled after 20s")
	assert.False(t, tb.allow("global"))

	assert.True(t, newCreateSessionLimiter().allow("global"), "a fresh limiter shares no state")
}

// TestCreateSession_should_ReturnRateLimitExceeded_When_InjectedBucketExhausted
// proves the handler draws from its injected bucket. The empty request would
// fail validation, so this also pins that the limiter runs before validation.
func TestCreateSession_should_ReturnRateLimitExceeded_When_InjectedBucketExhausted(t *testing.T) {
	t.Parallel()
	tb := newCreateSessionLimiter()
	for tb.allow("global") {
	}
	lh := &lifecycleHandlers{store: &mcptest.StubStore{}, createLimiter: tb}
	res, err := lh.createSession(context.Background(), mcpgo.CallToolRequest{})
	require.NoError(t, err)
	m := mcptest.ParseResult(t, res)
	assert.Equal(t, false, m["success"])
	assert.Equal(t, string(mcpkit.ErrRateLimitExceeded), m["error"].(map[string]interface{})["code"])
}

// TestRegisterLifecycleTools_should_IncludeAllBuiltinsInProgramEnum_When_SvcIsWired
// pins AC1/AC4's schema-level claim: create_session's program property must
// no longer hardcode Enum("claude", "aider") -- bash and opencode are the two
// clearest previously-unreachable built-ins (research/features.md).
func TestRegisterLifecycleTools_should_IncludeAllBuiltinsInProgramEnum_When_SvcIsWired(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)
	s := mcpserver.NewMCPServer("test", "0.0.0")
	registerLifecycleTools(s, lh)

	tool := s.GetTool("create_session")
	require.NotNil(t, tool, "create_session must be registered")

	programProp, ok := tool.Tool.InputSchema.Properties["program"].(map[string]any)
	require.True(t, ok, "program property must be a map[string]any, got %#v", tool.Tool.InputSchema.Properties["program"])

	desc, _ := programProp["description"].(string)
	assert.NotEmpty(t, desc, "program property must document valid values")

	enum, ok := programProp["enum"].([]string)
	require.True(t, ok, "program property must have an enum when svc is wired, got %#v", programProp["enum"])
	assert.Contains(t, enum, "bash")
	assert.Contains(t, enum, "opencode")
}

// createSessionArgs builds a minimal create_session request map for title in
// a fresh temp directory (directory session type, no worktree/GitHub I/O).
func createSessionArgs(t *testing.T, title string, extra map[string]interface{}) map[string]interface{} {
	t.Helper()
	args := map[string]interface{}{
		"title": title,
		"path":  t.TempDir(),
	}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

// destroyMCPCreatedSession cleans up a session created directly through
// lh.svc, mirroring server/services' destroyCreatedSession -- that helper's
// svc.waitForPendingCleanup() call is unexported outside the services
// package, so this uses the exported DeleteSession RPC instead.
func destroyMCPCreatedSession(t *testing.T, svc any, id string) {
	t.Helper()
	_, err := svc.(interface {
		DeleteSession(context.Context, *connect.Request[sessionv1.DeleteSessionRequest]) (*connect.Response[sessionv1.DeleteSessionResponse], error)
	}).DeleteSession(context.Background(), connect.NewRequest(&sessionv1.DeleteSessionRequest{Id: id}))
	if err != nil {
		t.Logf("destroyMCPCreatedSession: cleanup for %q failed (non-fatal): %v", id, err)
	}
}

// TestCreateSession_should_AcceptPreviouslyUnreachableBuiltin_When_ProgramIsBash
// pins AC1: "bash" was a real, always-supported built-in (sessiondefaults.BuiltInPrograms)
// that the old hardcoded Enum("claude", "aider") silently rejected before it ever
// reached the backend. It must also carry no ProgramWarning, since it is a
// recognized program (Story 1.2.1's AC).
func TestCreateSession_should_AcceptPreviouslyUnreachableBuiltin_When_ProgramIsBash(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "program-test-bash", map[string]interface{}{
		"program": "bash",
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	assert.Empty(t, m["program_warning"], "a recognized built-in must not set program_warning")
}

// TestCreateSession_should_AcceptCustomProgram_When_RegisteredViaUpsertProgramConfig
// pins AC1's headline scenario: a custom program registered via
// UpsertProgramConfig must be accepted by create_session's MCP schema, not
// just the ConnectRPC API directly.
func TestCreateSession_should_AcceptCustomProgram_When_RegisteredViaUpsertProgramConfig(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)
	upsertTestCustomProgram(t, lh.svc)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "program-test-custom", map[string]interface{}{
		"program": testCustomProgramID,
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	assert.Empty(t, m["program_warning"], "a registered custom program must not set program_warning")
}

// TestCreateSession_should_AcceptAiderUnchanged_When_ProgramIsExplicitlyAider
// is AC3's regression pin: explicit program="aider" must keep working.
func TestCreateSession_should_AcceptAiderUnchanged_When_ProgramIsExplicitlyAider(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "program-test-aider", map[string]interface{}{
		"program": "aider",
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	assert.Empty(t, m["program_warning"])
}

// TestCreateSession_should_DefaultToClaudeProgram_When_ProgramOmitted pins
// AC3's default-unchanged claim: omitting program entirely must still
// default to "claude" (via defaultProgramID) and must never itself warn.
func TestCreateSession_should_DefaultToClaudeProgram_When_ProgramOmitted(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "program-test-default", nil)))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	assert.Empty(t, m["program_warning"], "the default program must never itself warn")
}

// TestCreateSession_should_SetProgramWarning_When_ProgramNotInKnownList pins
// AC4's non-fatal-warning mechanism: a typo'd/unrecognized program must still
// succeed (a custom program registered after server start must still work),
// but must warn so the calling agent isn't left silently guessing.
func TestCreateSession_should_SetProgramWarning_When_ProgramNotInKnownList(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "program-test-typo", map[string]interface{}{
		"program": "clade",
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "an unrecognized program must warn, not reject, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	warning, _ := m["program_warning"].(string)
	assert.Contains(t, warning, "clade")
}

// TestRegisterLifecycleTools_should_OmitEnum_When_SvcIsNil pins that
// registerLifecycleTools actually wires programSchemaOptions' nil-safe path
// through at registration time (its own contract is unit-tested directly in
// tools_program_common_test.go). registerLifecycleTools runs unconditionally
// in NewCore regardless of svc's nilness, so this schema-registration path
// does run in practice — unlike lh.createSession itself, which has no
// nil-svc-safe path and is out of scope here.
func TestRegisterLifecycleTools_should_OmitEnum_When_SvcIsNil(t *testing.T) {
	lh := &lifecycleHandlers{store: &mcptest.StubStore{}, svc: nil}
	s := mcpserver.NewMCPServer("test", "0.0.0")
	registerLifecycleTools(s, lh)

	tool := s.GetTool("create_session")
	require.NotNil(t, tool)
	programProp, ok := tool.Tool.InputSchema.Properties["program"].(map[string]any)
	require.True(t, ok)

	_, hasEnum := programProp["enum"]
	assert.False(t, hasEnum, "program property must have no enum when svc is nil")
}

func TestCreateSession_should_ReturnUIURL_When_PublicURLConfigured(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)
	lh.publicURL = "https://workspace.example.com"

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "ui-url-test-set", map[string]interface{}{
		"program": "bash",
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	id := m["session"].(map[string]interface{})["id"].(string)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, id) })
	link, err := url.Parse(m["ui_url"].(string))
	require.NoError(t, err)
	assert.Equal(t, "https://workspace.example.com", link.Scheme+"://"+link.Host)
	assert.Equal(t, m["ui_url"], m["session"].(map[string]interface{})["ui_url"])
	stableID := link.Query().Get("session")
	assert.NotEqual(t, "ui-url-test-set", stableID, "the UI resolves sessions by stable ID first, so link by it, not the title")
	data, err := lh.store.FindInstanceDataByID(stableID)
	require.NoError(t, err)
	assert.Equal(t, "ui-url-test-set", data.Title)
}

func TestCreateSession_should_OmitUIURL_When_PublicURLUnset(t *testing.T) {
	lh := newWorktreeGuardHandlers(t)

	res, err := lh.createSession(context.Background(), mcptest.MakeToolReq(createSessionArgs(t, "ui-url-test-unset", map[string]interface{}{
		"program": "bash",
	})))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "expected success, got: %+v", m)
	t.Cleanup(func() { destroyMCPCreatedSession(t, lh.svc, m["session"].(map[string]interface{})["id"].(string)) })
	assert.NotContains(t, m, "ui_url")
}

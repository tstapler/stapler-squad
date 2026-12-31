package services

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// wideningCalls lists every RPC that can grant an agent more than it has.
func wideningCalls(svc *SessionService) map[string]func(context.Context) error {
	create := func(msg *sessionv1.CreateSessionRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			msg.Title, msg.Path = "widening", "/nonexistent/widening"
			_, err := svc.CreateSession(ctx, connect.NewRequest(msg))
			return err
		}
	}
	update := func(msg *sessionv1.UpdateSessionRequest) func(context.Context) error {
		return func(ctx context.Context) error {
			msg.Id = "widening-target"
			_, err := svc.UpdateSession(ctx, connect.NewRequest(msg))
			return err
		}
	}
	yes, custom := true, "claude --dangerously-skip-permissions"
	return map[string]func(context.Context) error{
		"write a Claude config file": func(ctx context.Context) error {
			_, err := svc.UpdateClaudeConfig(ctx, connect.NewRequest(&sessionv1.UpdateClaudeConfigRequest{Filename: "../outside"}))
			return err
		},
		"replace the Slack config": func(ctx context.Context) error {
			secret := "replacement"
			_, err := svc.UpdateSlackConfig(ctx, connect.NewRequest(&sessionv1.UpdateSlackConfigRequest{SigningSecret: secret}))
			return err
		},
		"save a program": func(ctx context.Context) error {
			_, err := svc.UpsertProgramConfig(ctx, connect.NewRequest(&sessionv1.UpsertProgramConfigRequest{}))
			return err
		},
		"save a directory rule": func(ctx context.Context) error {
			_, err := svc.UpsertDirectoryRule(ctx, connect.NewRequest(&sessionv1.UpsertDirectoryRuleRequest{}))
			return err
		},
		"save a profile": func(ctx context.Context) error {
			_, err := svc.UpsertProfile(ctx, connect.NewRequest(&sessionv1.UpsertProfileRequest{}))
			return err
		},
		"save an alias": func(ctx context.Context) error {
			_, err := svc.UpsertAlias(ctx, connect.NewRequest(&sessionv1.UpsertAliasRequest{}))
			return err
		},
		"change the global defaults": func(ctx context.Context) error {
			_, err := svc.UpdateGlobalDefaults(ctx, connect.NewRequest(&sessionv1.UpdateGlobalDefaultsRequest{AutoYes: true}))
			return err
		},
		"create with auto_approve":      create(&sessionv1.CreateSessionRequest{AutoApprove: true}),
		"create with auto_yes":          create(&sessionv1.CreateSessionRequest{AutoYes: true}),
		"create with permission_mode":   create(&sessionv1.CreateSessionRequest{PermissionMode: "bypassPermissions"}),
		"create with cli_flags":         create(&sessionv1.CreateSessionRequest{CliFlags: "--x"}),
		"create with extra_args":        create(&sessionv1.CreateSessionRequest{ExtraArgs: []string{"--x"}}),
		"create with env_vars":          create(&sessionv1.CreateSessionRequest{EnvVars: map[string]string{"A": "b"}}),
		"create with allowed_tools":     create(&sessionv1.CreateSessionRequest{AllowedTools: "Bash"}),
		"create a free-form program":    create(&sessionv1.CreateSessionRequest{Program: custom}),
		"create a shell":                create(&sessionv1.CreateSessionRequest{Program: "bash"}),
		"turn on auto_approve":          update(&sessionv1.UpdateSessionRequest{AutoApprove: &yes}),
		"switch to a free-form program": update(&sessionv1.UpdateSessionRequest{Program: &custom}),
	}
}

func addWideningTarget(t *testing.T, fix *forkTestFixture) {
	t.Helper()
	svctest.AddInstanceToPoller(fix.poller, instance.NewWithData(fields.Data{
		Title: "widening-target", Path: "/tmp/test", Status: domain.Paused, Program: "claude",
		Permissions: domain.GetManagedPermissions(), CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))
}

func TestOwnerGate_should_RefuseEveryWideningCall_When_TheCallerIsNotSignedIn(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	fix.svc.ownerOnlyApprovals = func() bool { return true }
	addWideningTarget(t, fix)

	for name, call := range wideningCalls(fix.svc) {
		err := call(context.Background())
		assert.Truef(t, middleware.IsOwnerSignInRequired(err), "%s: got %v", name, err)
	}
}

func TestOwnerGate_should_NotAskForSignIn_When_TheFlagIsOffOrTheOwnerAsks(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]bool{"flag off": false, "owner": true} {
		fix := setupForkTestFixture(t)
		t.Cleanup(fix.cleanup)
		fix.svc.ownerOnlyApprovals = func() bool { return on }
		addWideningTarget(t, fix)
		ctx := context.Background()
		if on {
			ctx = middleware.ContextWithOwnerSession(ctx)
		}
		for call, run := range wideningCalls(fix.svc) {
			err := run(ctx)
			require.Falsef(t, middleware.IsOwnerSignInRequired(err), "%s, %s: got %v", name, call, err)
		}
	}
}

func TestOwnerGate_should_AllowAPlainSession_When_TheCallerIsNotSignedIn(t *testing.T) {
	t.Parallel()
	svc := ownerGateService(t)
	for _, program := range []string{"", "claude", "aider", "claude --model claude-sonnet-5-6"} {
		_, err := svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
			Title: "plain", Path: "/nonexistent/plain", Program: program, PermissionMode: "plan",
		}))
		assert.Falsef(t, middleware.IsOwnerSignInRequired(err), "%q: got %v", program, err)
	}
}

func TestIsRegisteredAgentProgram_should_RefuseAModelValue_When_ItReadsAsAFlag(t *testing.T) {
	t.Parallel()
	for _, program := range []string{"claude --model -x", "claude --model --x", "claude --model .x"} {
		assert.Falsef(t, isRegisteredAgentProgram(program), "%q", program)
	}
	assert.True(t, isRegisteredAgentProgram("claude --model claude-sonnet-5-6"))
}

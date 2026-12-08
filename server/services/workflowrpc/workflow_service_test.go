package workflowrpc

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/webhooktrigger"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	entsession "github.com/tstapler/stapler-squad/session/ent/session"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// mockScheduler is a test double for WorkflowSchedulerInterface.
type mockScheduler struct {
	reloadCalled    bool
	removeCalled    bool
	fireNowCalled   bool
	lastAttachments []string
	reloadErr       error
}

func (m *mockScheduler) Reload(_ context.Context, _ *ent.Workflow) error {
	m.reloadCalled = true
	return m.reloadErr
}

func (m *mockScheduler) Remove(_ string) error {
	m.removeCalled = true
	return nil
}

func (m *mockScheduler) FireNow(_ context.Context, _ *ent.Workflow, _ string, attachments []string) (string, error) {
	m.fireNowCalled = true
	m.lastAttachments = attachments
	return "test-session-id", nil
}

// createTestEntClient opens an in-memory SQLite database with full migrations.
func createTestEntClient(t *testing.T) *session.EntRepository {
	t.Helper()
	return session.NewTestEntRepository(t)
}

// createTestWorkflowService builds a WorkflowService over an in-memory SQLite ent client.
func createTestWorkflowService(t *testing.T) *WorkflowService {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	repo := createTestEntClient(t)
	workflowRepo := stagecfg.NewEntWorkflowRepository(repo.GetEntClient())
	return NewWorkflowService(workflowRepo, nil /* scheduler nil OK for CRUD tests */, storage)
}

// TestCreateWorkflow_HappyPath checks that a valid workflow is persisted.
func TestCreateWorkflow_HappyPath(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "test-wf",
		Name:            "Test Workflow",
		Command:         "do something",
		TargetDirectory: "/tmp/test",
	})
	resp, err := svc.CreateWorkflow(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Workflow)
	assert.Equal(t, "test-wf", resp.Msg.Workflow.Slug)
	assert.Equal(t, "Test Workflow", resp.Msg.Workflow.Name)
	assert.NotEmpty(t, resp.Msg.Workflow.Id)
}

// TestCreateWorkflow_Enabled_DefaultsTrueAndRoundTrips verifies the dedicated Enabled
// field (webhook-triggers verify follow-ups AC0-3): a create request that never sets
// enabled defaults to true, and an explicit false round-trips unchanged — independent
// of cron_enabled, which is left at its own zero-value default (false) here.
func TestCreateWorkflow_Enabled_DefaultsTrueAndRoundTrips(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	defaulted, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "enabled-default-wf", Name: "Defaulted", Command: "cmd", TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	assert.True(t, defaulted.Msg.Workflow.Enabled, "enabled must default to true when the request doesn't set it")

	explicit, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "enabled-explicit-false-wf", Name: "Explicit False", Command: "cmd", TargetDirectory: "/tmp/test",
		Enabled: proto.Bool(false),
	}))
	require.NoError(t, err)
	assert.False(t, explicit.Msg.Workflow.Enabled, "an explicit enabled=false must round-trip, not be silently overridden to true")
	assert.False(t, explicit.Msg.Workflow.CronEnabled, "cronEnabled is unaffected by enabled and keeps its own default")
}

// TestUpdateWorkflow_Enabled_IndependentOfCronEnabled verifies UpdateWorkflow can flip
// enabled without touching cronEnabled and vice versa — the two fields must not be
// coupled at the RPC layer (webhook-triggers verify follow-ups AC0-3).
func TestUpdateWorkflow_Enabled_IndependentOfCronEnabled(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	created, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "enabled-independent-wf", Name: "Independent", Command: "cmd", TargetDirectory: "/tmp/test",
		TriggerType: "webhook", WebhookSlug: "enabled-independent-slug", CronEnabled: true,
	}))
	require.NoError(t, err)
	id := created.Msg.Workflow.Id
	require.True(t, created.Msg.Workflow.Enabled)
	require.True(t, created.Msg.Workflow.CronEnabled)

	resp, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id: id, Enabled: proto.Bool(false),
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.Workflow.Enabled, "enabled must be updatable")
	assert.True(t, resp.Msg.Workflow.CronEnabled, "cronEnabled must be untouched by an enabled-only update")
}

// TestCreateWorkflow_InvalidSlug verifies that a slug with uppercase is rejected.
func TestCreateWorkflow_InvalidSlug(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "Bad-Slug",
		Name:            "Test",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	})
	_, err := svc.CreateWorkflow(ctx, req)
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestCreateWorkflow_DuplicateSlug verifies AlreadyExists is returned.
func TestCreateWorkflow_DuplicateSlug(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "dup-slug",
		Name:            "First",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	})
	_, err := svc.CreateWorkflow(ctx, req)
	require.NoError(t, err)

	req2 := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "dup-slug",
		Name:            "Second",
		Command:         "cmd2",
		TargetDirectory: "/tmp/test",
	})
	_, err2 := svc.CreateWorkflow(ctx, req2)
	require.Error(t, err2)
	assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err2))
}

// TestListWorkflows verifies workflows are listed after creation.
func TestListWorkflows(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	// Create two workflows.
	for _, slug := range []string{"wf-one", "wf-two"} {
		_, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
			Slug:            slug,
			Name:            slug,
			Command:         "cmd",
			TargetDirectory: "/tmp/test",
		}))
		require.NoError(t, err)
	}

	resp, err := svc.ListWorkflows(ctx, connect.NewRequest(&sessionv1.ListWorkflowsRequest{}))
	require.NoError(t, err)
	assert.Len(t, resp.Msg.Workflows, 2)
}

// TestDeleteWorkflow verifies a workflow is removed.
func TestDeleteWorkflow(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "delete-me",
		Name:            "Delete Me",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	_, err = svc.DeleteWorkflow(ctx, connect.NewRequest(&sessionv1.DeleteWorkflowRequest{Id: id}))
	require.NoError(t, err)

	listResp, err := svc.ListWorkflows(ctx, connect.NewRequest(&sessionv1.ListWorkflowsRequest{}))
	require.NoError(t, err)
	assert.Empty(t, listResp.Msg.Workflows)
}

// TestUpdateWorkflow verifies that a workflow's name is updated.
func TestUpdateWorkflow(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-me",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	updateResp, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:   id,
		Name: proto.String("Updated"),
	}))
	require.NoError(t, err)
	assert.Equal(t, "Updated", updateResp.Msg.Workflow.Name)
}

// TestUpdateWorkflow_ConcurrentWrites_SecondCallerGetsConflict verifies the
// optimistic-concurrency CAS (webhook-triggers verify follow-ups AC9): two
// UpdateWorkflow calls built from the same expected_updated_at — the shape of two
// browser tabs both loading the same row, then both saving — must not both silently
// apply. The first succeeds; the second, still holding the pre-first-write
// updated_at, is rejected with CodeAborted rather than overwriting the first caller's
// change.
func TestUpdateWorkflow_ConcurrentWrites_SecondCallerGetsConflict(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	created, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "cas-rpc-wf", Name: "Original", Command: "cmd", TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := created.Msg.Workflow.Id
	staleUpdatedAt := created.Msg.Workflow.UpdatedAt

	first, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id: id, Name: proto.String("First Writer"), ExpectedUpdatedAt: staleUpdatedAt,
	}))
	require.NoError(t, err, "the first caller, whose expected_updated_at matches, must succeed")
	assert.Equal(t, "First Writer", first.Msg.Workflow.Name)

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id: id, Name: proto.String("Second Writer"), ExpectedUpdatedAt: staleUpdatedAt,
	}))
	require.Error(t, err, "the second caller, still holding the pre-first-write updated_at, must be rejected")
	assert.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	// The row must reflect the first (accepted) write only.
	final, err := svc.repo.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	assert.Equal(t, "First Writer", final.Name)
}

// TestUpdateWorkflow_NoExpectedUpdatedAt_AlwaysWrites_LikeBeforeCAS proves an existing
// single-writer caller that never sends expected_updated_at keeps working exactly as
// before AC9 — no precondition, always writes, including twice in a row against the
// same original snapshot.
func TestUpdateWorkflow_NoExpectedUpdatedAt_AlwaysWrites_LikeBeforeCAS(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	created, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "no-cas-wf", Name: "Original", Command: "cmd", TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := created.Msg.Workflow.Id

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id: id, Name: proto.String("First"),
	}))
	require.NoError(t, err)

	second, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id: id, Name: proto.String("Second"),
	}))
	require.NoError(t, err, "omitting expected_updated_at must apply no precondition, matching pre-CAS behavior")
	assert.Equal(t, "Second", second.Msg.Workflow.Name)
}

// TestCreateWorkflow_MissingCommand verifies validation catches empty command.
func TestCreateWorkflow_MissingCommand(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "no-cmd",
		Name:            "No Command",
		Command:         "", // missing
		TargetDirectory: "/tmp/test",
	})
	_, err := svc.CreateWorkflow(ctx, req)
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestCreateWorkflow_MalformedModel verifies a whitespace-bearing model value is
// rejected at save time rather than silently accepted to fail later at fire time.
func TestCreateWorkflow_MalformedModel(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "bad-model",
		Name:            "Bad Model",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		Model:           "family: sonnet",
	})
	_, err := svc.CreateWorkflow(ctx, req)
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestCreateWorkflow_ValidFamilyModel verifies a namespaced family alias is accepted.
func TestCreateWorkflow_ValidFamilyModel(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	req := connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "family-model",
		Name:            "Family Model",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		Model:           "family:sonnet",
	})
	resp, err := svc.CreateWorkflow(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "family:sonnet", resp.Msg.Workflow.Model)
}

// TestUpdateWorkflow_MalformedModel verifies UpdateWorkflow applies the same
// save-time model validation as CreateWorkflow.
func TestUpdateWorkflow_MalformedModel(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-bad-model",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:    createResp.Msg.Workflow.Id,
		Model: proto.String("claude-sonnet-4-6; rm -rf /"),
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestCreateWorkflow_WithCronEnabled_CallsReload verifies that creating a cron-enabled
// workflow invokes Reload on the scheduler.
func TestCreateWorkflow_WithCronEnabled_CallsReload(t *testing.T) {
	t.Parallel()
	workflowSvc := createTestWorkflowService(t)
	ctx := context.Background()

	mock := &mockScheduler{}
	workflowSvc.scheduler = mock

	_, err := workflowSvc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "cron-wf",
		Name:            "Cron Workflow",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		CronExpression:  "0 9 * * 1",
		CronEnabled:     true,
	}))
	require.NoError(t, err)
	assert.True(t, mock.reloadCalled, "Reload should have been called after cron-enabled create")
}

// TestDeleteWorkflow_CallsSchedulerRemove verifies that deleting a workflow
// invokes Remove on the scheduler.
func TestDeleteWorkflow_CallsSchedulerRemove(t *testing.T) {
	t.Parallel()
	workflowSvc := createTestWorkflowService(t)
	ctx := context.Background()

	mock := &mockScheduler{}
	workflowSvc.scheduler = mock

	createResp, err := workflowSvc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "remove-me",
		Name:            "Remove Me",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	_, err = workflowSvc.DeleteWorkflow(ctx, connect.NewRequest(&sessionv1.DeleteWorkflowRequest{Id: id}))
	require.NoError(t, err)
	assert.True(t, mock.removeCalled, "Remove should have been called after delete")
}

// TestRunWorkflow_HappyPath verifies that RunWorkflow returns the session ID from FireNow.
func TestRunWorkflow_HappyPath(t *testing.T) {
	t.Parallel()
	workflowSvc := createTestWorkflowService(t)
	ctx := context.Background()

	mock := &mockScheduler{}
	workflowSvc.scheduler = mock

	createResp, err := workflowSvc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "run-me",
		Name:            "Run Me",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	runResp, err := workflowSvc.RunWorkflow(ctx, connect.NewRequest(&sessionv1.RunWorkflowRequest{
		Id:  id,
		Arg: "some-arg",
	}))
	require.NoError(t, err)
	assert.Equal(t, "test-session-id", runResp.Msg.SessionId)
	assert.True(t, mock.fireNowCalled, "FireNow should have been called")
}

// TestRunWorkflow_NotFound verifies that RunWorkflow returns CodeNotFound for unknown IDs.
func TestRunWorkflow_NotFound(t *testing.T) {
	t.Parallel()
	workflowSvc := createTestWorkflowService(t)
	ctx := context.Background()

	mock := &mockScheduler{}
	workflowSvc.scheduler = mock

	_, err := workflowSvc.RunWorkflow(ctx, connect.NewRequest(&sessionv1.RunWorkflowRequest{
		Id:  "00000000-0000-0000-0000-000000000000",
		Arg: "",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// TestCreateWorkflow_TriggerTypeMismatch_Rejected verifies Task 1.1.1e's save-time
// validation: a request whose populated match-criteria fields don't match the
// declared trigger_type is rejected with CodeInvalidArgument.
func TestCreateWorkflow_TriggerTypeMismatch_Rejected(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  *sessionv1.CreateWorkflowRequest
	}{
		{
			name: "manual trigger_type with webhook_slug set",
			req: &sessionv1.CreateWorkflowRequest{
				Slug:            "mismatch-manual-slug",
				Name:            "Mismatch",
				Command:         "cmd",
				TargetDirectory: "/tmp/test",
				TriggerType:     "manual",
				WebhookSlug:     "jira-ticket",
			},
		},
		{
			name: "cron trigger_type with github_repo set",
			req: &sessionv1.CreateWorkflowRequest{
				Slug:            "mismatch-cron-repo",
				Name:            "Mismatch",
				Command:         "cmd",
				TargetDirectory: "/tmp/test",
				TriggerType:     "cron",
				CronExpression:  "0 9 * * 1",
				CronEnabled:     true,
				GithubRepo:      "owner/repo",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := createTestWorkflowService(t)
			ctx := context.Background()

			_, err := svc.CreateWorkflow(ctx, connect.NewRequest(tt.req))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

// TestCreateWorkflow_WebhookTriggerType_CronEnabledTrue_Accepted proves the fix for a
// bug found during Phase 7 review: validateTriggerTypeFieldConsistency originally
// rejected cron_enabled=true for any non-"cron" trigger_type. cron_enabled has since
// been decoupled from the generic per-trigger enable flag (that role now belongs to
// the dedicated Enabled field — webhook-triggers verify follow-ups AC0-3), but the
// original validation bug this test guards against was never about the flag's
// *meaning* — it was that the check rejected the field/type combination outright. This
// must still be accepted, and (per TestScheduler_Start_DoesNotRegisterMismatchedTriggerAsCron /
// TestScheduler_Reload_DoesNotRegisterMismatchedTriggerAsCron in scheduler_test.go)
// never causes the resulting row to register as a cron entry, since that gate
// independently requires trigger_type=="cron" too.
func TestCreateWorkflow_WebhookTriggerType_CronEnabledTrue_Accepted(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	resp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "enabled-webhook-wf",
		Name:            "Enabled Webhook Trigger",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "enabled-webhook",
		CronEnabled:     true, // vestigial for this trigger type — must not be rejected
	}))
	require.NoError(t, err, "cron_enabled=true must be accepted for a non-cron trigger_type")
	assert.True(t, resp.Msg.Workflow.CronEnabled)
	assert.Equal(t, "webhook", resp.Msg.Workflow.TriggerType)
}

// TestCreateWorkflow_WebhookTrigger_RoundTripsByWebhookSlug verifies Story 1.1.1's
// acceptance criteria: a Workflow row created with trigger_type="webhook" and a
// webhook_slug is retrievable via GetByWebhookSlug.
func TestCreateWorkflow_WebhookTrigger_RoundTripsByWebhookSlug(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	resp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "jira-ticket-wf",
		Name:            "Jira Ticket Trigger",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "jira-ticket",
		EventFilter:     "issue.created",
	}))
	require.NoError(t, err)
	assert.Equal(t, "webhook", resp.Msg.Workflow.TriggerType)
	assert.Equal(t, "jira-ticket", resp.Msg.Workflow.WebhookSlug)
	assert.Empty(t, resp.Msg.Workflow.CronExpression)
	assert.False(t, resp.Msg.Workflow.CronEnabled)

	wf, err := svc.repo.GetByWebhookSlug(ctx, "jira-ticket")
	require.NoError(t, err)
	assert.Equal(t, resp.Msg.Workflow.Id, wf.ID.String())
}

// TestUpdateWorkflow_TriggerTypeMismatch_Rejected verifies the same validation applies
// to UpdateWorkflow, evaluated against the *effective* (existing-row-merged-with-
// request) state — not just the request's own fields in isolation.
func TestUpdateWorkflow_TriggerTypeMismatch_Rejected(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-mismatch",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "existing-slug",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	// Flip trigger_type to "manual" while leaving the existing webhook_slug populated —
	// the effective state (trigger_type=manual, webhook_slug=existing-slug) is a genuine
	// mismatch: a manual trigger has no business retaining a webhook routing slug.
	// (cron_enabled=true alone is NOT tested here as a mismatch — it's accepted for any
	// trigger_type, vestigial-but-harmless outside "cron"; see
	// TestUpdateWorkflow_CronEnabledTrue_AcceptedForNonCronTriggerType below.)
	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:          id,
		TriggerType: proto.String("manual"),
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestUpdateWorkflow_CronEnabledTrue_AcceptedForNonCronTriggerType is the UpdateWorkflow
// sibling of TestCreateWorkflow_WebhookTriggerType_CronEnabledTrue_Accepted: setting
// cron_enabled=true on an existing non-cron trigger must succeed, not be rejected as a
// trigger-type mismatch — cron_enabled no longer gates whether the trigger fires (see
// Enabled), but validateTriggerTypeFieldConsistency must still accept the combination.
func TestUpdateWorkflow_CronEnabledTrue_AcceptedForNonCronTriggerType(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-enable-webhook",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "update-enable-slug",
		CronEnabled:     false,
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	resp, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:          id,
		CronEnabled: proto.Bool(true),
	}))
	require.NoError(t, err, "enabling an existing webhook trigger via cron_enabled must be accepted")
	assert.True(t, resp.Msg.Workflow.CronEnabled)
	assert.Equal(t, "webhook", resp.Msg.Workflow.TriggerType)
}

// TestUpdateWorkflow_UnrelatedFieldChange_NotSpuriouslyRejected verifies that an
// UpdateWorkflow call touching only an unrelated field (not any trigger field) is not
// rejected by the trigger-type consistency check.
func TestUpdateWorkflow_UnrelatedFieldChange_NotSpuriouslyRejected(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-unrelated",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "cron",
		CronEnabled:     true,
		CronExpression:  "0 9 * * 1",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	updateResp, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:          id,
		Description: proto.String("updated description"),
	}))
	require.NoError(t, err)
	assert.Equal(t, "cron", updateResp.Msg.Workflow.TriggerType)
	assert.Equal(t, "updated description", updateResp.Msg.Workflow.Description)
}

// TestUpdateWorkflow_MultipleFields verifies that multiple fields can be updated
// simultaneously and that unaffected fields remain unchanged.
func TestUpdateWorkflow_MultipleFields(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "multi-update",
		Name:            "Original Name",
		Command:         "original-cmd",
		TargetDirectory: "/tmp/original",
		Description:     "original desc",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	updateResp, err := svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:              id,
		Name:            proto.String("Updated Name"),
		Command:         proto.String("new-cmd"),
		TargetDirectory: proto.String("/tmp/new"),
	}))
	require.NoError(t, err)

	updated := updateResp.Msg.Workflow
	assert.Equal(t, "Updated Name", updated.Name)
	assert.Equal(t, "new-cmd", updated.Command)
	assert.Equal(t, "/tmp/new", updated.TargetDirectory)
	// Unchanged fields should retain original values.
	assert.Equal(t, "multi-update", updated.Slug)
	assert.Equal(t, "original desc", updated.Description)
}

// TestCreateWorkflow_MalformedPromptTemplate_Rejected verifies Task 3.1.1b: a
// syntactically invalid prompt_template is rejected at save time with
// CodeInvalidArgument rather than only surfacing at fire time.
func TestCreateWorkflow_MalformedPromptTemplate_Rejected(t *testing.T) {
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	_, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "bad-prompt-template",
		Name:            "Bad Template",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		PromptTemplate:  "Fix {{.issue.key",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestCreateWorkflow_ValidPromptTemplate_Accepted is the control case: a syntactically
// valid prompt_template is accepted and persisted.
func TestCreateWorkflow_ValidPromptTemplate_Accepted(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	resp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "good-prompt-template",
		Name:            "Good Template",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		PromptTemplate:  "Fix {{.issue.key}}",
	}))
	require.NoError(t, err)
	assert.Equal(t, "Fix {{.issue.key}}", resp.Msg.Workflow.PromptTemplate)
}

// TestUpdateWorkflow_MalformedPromptTemplate_Rejected is UpdateWorkflow's sibling of
// TestCreateWorkflow_MalformedPromptTemplate_Rejected.
func TestUpdateWorkflow_MalformedPromptTemplate_Rejected(t *testing.T) {
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "update-bad-template",
		Name:            "Original",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:             id,
		PromptTemplate: proto.String("Fix {{.issue.key"),
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// decryptStoredSecret reverses encryptWebhookSecret with cfg's machine key.
func decryptStoredSecret(t *testing.T, cfg *config.Config, enc string) string {
	t.Helper()
	key, err := cfg.GetOrCreateEncryptionKey()
	require.NoError(t, err)
	secret, err := domain.DecryptToken(key, enc)
	require.NoError(t, err)
	return secret
}

// ─── webhook_secret (Phase 7 follow-up, Task 7.2) ──────────────────────────────
//
// These tests use webhookTestInfra (webhook_handler_test_helpers_test.go) rather than
// createTestWorkflowService, specifically because it isolates STAPLER_SQUAD_TEST_DIR —
// encryptWebhookSecret (workflow_service.go) calls config.LoadConfig(), which without
// that isolation would read/write the developer's real ~/.stapler-squad/config.json.
//
// The first two tests below verify the round trip via domain.DecryptToken (the inverse of encryptWebhookSecret) +
// VerifyWebhookSecret directly (the exact two functions GenericWebhookHandler.Handle
// itself calls for HMAC verification). TestCreateWorkflow_WebhookSecret_FullHTTPRoundTrip
// closes the loop further by driving an actual HTTP request through
// GenericWebhookHandler.Handle end-to-end — this was blocked until
// validateTriggerTypeFieldConsistency's cron_enabled/trigger_type conflation bug was
// fixed (found via this exact gap): the check originally rejected cron_enabled=true for
// any non-"cron" trigger_type, and at the time GenericWebhookHandler.Handle gated on
// wf.CronEnabled as the generic per-trigger enabled flag (since replaced by the
// dedicated Enabled field — webhook-triggers verify follow-ups AC0-3) — making it
// impossible to ever enable (and therefore ever successfully fire) a webhook/
// github_push trigger created through the real RPC. See
// validateTriggerTypeFieldConsistency's doc comment for the original fix.

// TestCreateWorkflow_WebhookSecret_RoundTripsThroughHMACVerification proves the gap
// closed by CreateWorkflowRequest.webhook_secret: a plaintext secret set via the RPC is
// encrypted, stored, and actually usable by the real inbound webhook HMAC verification
// logic (decryption + VerifyWebhookSecret) — not merely persisted in
// isolation.
func TestCreateWorkflow_WebhookSecret_RoundTripsThroughHMACVerification(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	svc := NewWorkflowService(infra.WorkflowRepo, nil, nil)
	ctx := context.Background()

	resp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "secret-rt-wf",
		Name:            "Secret Round Trip",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "secret-rt",
		WebhookSecret:   "s3cr3t-plain",
	}))
	require.NoError(t, err)
	assert.Equal(t, "secret-rt", resp.Msg.Workflow.WebhookSlug)

	wf, err := infra.WorkflowRepo.GetByID(ctx, uuid.MustParse(resp.Msg.Workflow.Id))
	require.NoError(t, err)
	require.NotEmpty(t, wf.WebhookSecretEncrypted, "webhook_secret must have been encrypted and stored")

	decrypted := decryptStoredSecret(t, infra.Cfg, wf.WebhookSecretEncrypted)
	assert.Equal(t, "s3cr3t-plain", decrypted)

	body := svctest.JiraTicketBody(t, "issue_created", nil, "PROJ-1", "fix it")
	goodSig := svctest.SignWebhook("s3cr3t-plain", body)
	assert.True(t, webhooktrigger.VerifyWebhookSecret(decrypted, body, goodSig),
		"a request signed with the plaintext secret sent via CreateWorkflow must verify")

	badSig := svctest.SignWebhook("wrong-secret", body)
	assert.False(t, webhooktrigger.VerifyWebhookSecret(decrypted, body, badSig),
		"a request signed with a different secret must not verify")
}

// TestUpdateWorkflow_WebhookSecret_OmittedLeavesExistingSecretUsable proves the "omit
// means unchanged" contract: an UpdateWorkflow call that changes an unrelated field and
// leaves webhook_secret empty must not clear the previously-set secret — it must still
// decrypt to the original value and verify requests signed with it.
func TestUpdateWorkflow_WebhookSecret_OmittedLeavesExistingSecretUsable(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	svc := NewWorkflowService(infra.WorkflowRepo, nil, nil)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "secret-upd-wf",
		Name:            "Secret Update",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "secret-upd",
		WebhookSecret:   "original-secret",
	}))
	require.NoError(t, err)

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:          createResp.Msg.Workflow.Id,
		Description: proto.String("updated description, no secret change"),
	}))
	require.NoError(t, err)

	wf, err := infra.WorkflowRepo.GetByID(ctx, uuid.MustParse(createResp.Msg.Workflow.Id))
	require.NoError(t, err)
	decrypted := decryptStoredSecret(t, infra.Cfg, wf.WebhookSecretEncrypted)
	assert.Equal(t, "original-secret", decrypted)

	body := svctest.JiraTicketBody(t, "issue_created", nil, "PROJ-1", "fix it")
	sig := svctest.SignWebhook("original-secret", body)
	assert.True(t, webhooktrigger.VerifyWebhookSecret(decrypted, body, sig))
}

// TestUpdateWorkflow_WebhookSecret_NonEmptyRotatesStoredSecret proves the complementary
// case: a non-empty webhook_secret on UpdateWorkflow actually rotates the stored secret
// — the old secret stops verifying and the new one takes over.
func TestUpdateWorkflow_WebhookSecret_NonEmptyRotatesStoredSecret(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	svc := NewWorkflowService(infra.WorkflowRepo, nil, nil)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "secret-rot-wf",
		Name:            "Secret Rotate",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "secret-rot",
		WebhookSecret:   "old-secret",
	}))
	require.NoError(t, err)

	_, err = svc.UpdateWorkflow(ctx, connect.NewRequest(&sessionv1.UpdateWorkflowRequest{
		Id:            createResp.Msg.Workflow.Id,
		WebhookSecret: "new-secret",
	}))
	require.NoError(t, err)

	wf, err := infra.WorkflowRepo.GetByID(ctx, uuid.MustParse(createResp.Msg.Workflow.Id))
	require.NoError(t, err)
	decrypted := decryptStoredSecret(t, infra.Cfg, wf.WebhookSecretEncrypted)
	assert.Equal(t, "new-secret", decrypted)

	body := svctest.JiraTicketBody(t, "issue_created", nil, "PROJ-1", "fix it")
	assert.False(t, webhooktrigger.VerifyWebhookSecret(decrypted, body, svctest.SignWebhook("old-secret", body)))
	assert.True(t, webhooktrigger.VerifyWebhookSecret(decrypted, body, svctest.SignWebhook("new-secret", body)))
}

// TestCreateWorkflow_WebhookSecret_FullHTTPRoundTrip is the true end-to-end proof: a
// webhook trigger created entirely through the public RPC surface (CreateWorkflow with
// webhook_secret, enabled defaulted to true since the request never sets it) actually
// fires when a real HTTP request signed with that secret hits
// GenericWebhookHandler.Handle — not merely "the secret is stored and the standalone
// verify function accepts it" (already covered above), but the full stack an operator
// using TriggerFormModal would exercise.
func TestCreateWorkflow_WebhookSecret_FullHTTPRoundTrip(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	svc := NewWorkflowService(infra.WorkflowRepo, infra.Scheduler, nil)
	ctx := context.Background()

	createResp, err := svc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug:            "e2e-webhook-wf",
		Name:            "End To End Webhook",
		Command:         "cmd",
		TargetDirectory: "/tmp/test",
		TriggerType:     "webhook",
		WebhookSlug:     "e2e-slug",
		WebhookSecret:   "e2e-plain-secret",
		EventFilter:     "issue_created",
		LabelFilter:     "urgent",
		PromptTemplate:  "Triage {{.issue.key}}: {{.issue.summary}}",
	}))
	require.NoError(t, err)
	assert.True(t, createResp.Msg.Workflow.Enabled, "enabled must default to true when the create request doesn't set it")

	h := webhooktrigger.NewGenericWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	body := svctest.JiraTicketBody(t, "issue_created", []string{"urgent"}, "PROJ-1", "fix it")
	sig := svctest.SignWebhook("e2e-plain-secret", body)

	rec := svctest.DoGenericWebhookRequest(t, mux, "e2e-slug", body, sig)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int32(1), infra.SessionSvc.CallCount.Load(),
		"a session must have been created via the real handler, not just the direct verify functions")

	req := infra.SessionSvc.LastRequest()
	require.NotNil(t, req)
	assert.Contains(t, req.InitialPrompt, "Triage PROJ-1: fix it")
}

// If this fails, IsArchived() stays false for every session this RPC archives,
// silently disabling every ADR-001 guard (poller, health checker, driver,
// stale-resume) for that population. The assertion is on IsArchived(), not the
// raw inst.ArchivedAt field: a raw field write sets the field too, so only the
// snapshot read distinguishes fixed from broken.
func TestArchiveWorkflowSessions_should_PublishSnapshotSoIsArchivedIsTrue_When_ArchivingInMemoryInstance(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	workflowID := uuid.New().String()

	stopped := instance.NewWithData(fields.Data{Title: "wf-archive-stopped", Status: domain.Stopped, WorkflowID: workflowID})
	active := instance.NewWithData(fields.Data{Title: "wf-archive-active", Status: domain.Active, WorkflowID: workflowID})

	poller := session.NewReviewQueuePoller(queue.NewReviewQueue(), nil, nil)
	poller.SetInstances([]*instance.Instance{stopped, active})
	svc.SetPoller(poller)

	_, err := svc.ArchiveWorkflowSessions(ctx, connect.NewRequest(&sessionv1.ArchiveWorkflowSessionsRequest{
		WorkflowId: workflowID,
	}))
	require.NoError(t, err)

	assert.True(t, stopped.IsArchived(),
		"IsArchived() must be true after ArchiveWorkflowSessions — a raw field write leaves the published snapshot stale")
	assert.False(t, active.IsArchived(),
		"control: an Active session is deliberately skipped by ArchiveWorkflowSessions")
}

// Same guard as the archive test above: the bulk DB archive alone leaves the live
// instance un-archived, so every ADR-001 guard still treats it as revivable.
func TestDeleteWorkflowFailedSessions_should_PublishSnapshotSoIsArchivedIsTrue_When_ArchivingInMemoryInstance(t *testing.T) {
	t.Parallel()
	svc := createTestWorkflowService(t)
	ctx := context.Background()

	workflowID := uuid.New().String()

	failed := instance.NewWithData(fields.Data{Title: "wf-delete-failed", Status: domain.Stopped, WorkflowID: workflowID})
	productive := instance.NewWithData(fields.Data{Title: "wf-delete-productive", Status: domain.Stopped, WorkflowID: workflowID})
	productive.SetLastMeaningfulOutput(time.Now())
	active := instance.NewWithData(fields.Data{Title: "wf-delete-active", Status: domain.Active, WorkflowID: workflowID})

	poller := session.NewReviewQueuePoller(queue.NewReviewQueue(), nil, nil)
	poller.SetInstances([]*instance.Instance{failed, productive, active})
	svc.SetPoller(poller)

	resp, err := svc.DeleteWorkflowFailedSessions(ctx, connect.NewRequest(&sessionv1.DeleteWorkflowFailedSessionsRequest{
		WorkflowId: workflowID,
	}))
	require.NoError(t, err)
	// These instances have no DB rows, so the in-memory archive stands on the live state alone.
	assert.Equal(t, int32(0), resp.Msg.DeletedCount)

	assert.True(t, failed.IsArchived(), "a Stopped session with no meaningful output must be archived in memory too")
	assert.False(t, productive.IsArchived(), "control: a Stopped session with output is not a failed session")
	assert.False(t, active.IsArchived(), "control: an Active session is never archived by this RPC")
}

func TestRunWorkflow_Attachments_ValidatedAndPassedToScheduler(t *testing.T) {
	t.Parallel()
	workflowSvc := createTestWorkflowService(t)
	ctx := context.Background()
	mock := &mockScheduler{}
	workflowSvc.scheduler = mock
	dir := t.TempDir()
	workflowSvc.SetAttachmentDir(dir)
	img := writeAttachmentFile(t, filepath.Join(dir, "a.png"))
	outside := writeAttachmentFile(t, filepath.Join(t.TempDir(), "b.png"))

	createResp, err := workflowSvc.CreateWorkflow(ctx, connect.NewRequest(&sessionv1.CreateWorkflowRequest{
		Slug: "att-run", Name: "Att", Command: "cmd {{input}}", TargetDirectory: "/tmp/test",
	}))
	require.NoError(t, err)
	id := createResp.Msg.Workflow.Id

	_, err = workflowSvc.RunWorkflow(ctx, connect.NewRequest(&sessionv1.RunWorkflowRequest{
		Id: id, AttachmentPaths: []string{outside},
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.False(t, mock.fireNowCalled, "a rejected attachment must not fire the workflow")

	_, err = workflowSvc.RunWorkflow(ctx, connect.NewRequest(&sessionv1.RunWorkflowRequest{
		Id: id, Arg: "x", AttachmentPaths: []string{img},
	}))
	require.NoError(t, err)
	resolved, err := filepath.EvalSymlinks(img)
	require.NoError(t, err)
	assert.Equal(t, []string{resolved}, mock.lastAttachments)
}

// seedWorkflowRow inserts a Stopped, never-productive session row for workflowID.
func seedWorkflowRow(t *testing.T, svc *WorkflowService, title, workflowID string) {
	t.Helper()
	client := svc.storage.(*session.Storage).GetEntClient()
	_, err := client.Session.Create().
		SetTitle(title).SetPath("/tmp/x").SetProgram("claude").SetStatus(int(domain.Stopped)).
		SetUUID(uuid.New().String()).SetWorkflowID(workflowID).Save(t.Context())
	require.NoError(t, err)
}

func archivedInDB(t *testing.T, svc *WorkflowService, title string) bool {
	t.Helper()
	client := svc.storage.(*session.Storage).GetEntClient()
	row, err := client.Session.Query().Where(entsession.Title(title)).Only(t.Context())
	require.NoError(t, err)
	return row.ArchivedAt != nil
}

// A DB row whose live instance is no longer eligible (revived after the row was written) must stay
// unarchived, or the row is archived while the instance runs.
func TestBulkArchiveRPCs_should_LeaveTheDBRowUnarchived_When_TheLiveInstanceIsNotEligible(t *testing.T) {
	t.Parallel()
	for _, rpc := range []string{"delete-failed", "archive"} {
		t.Run(rpc, func(t *testing.T) {
			t.Parallel()
			svc := createTestWorkflowService(t)
			wf := uuid.New().String()
			seedWorkflowRow(t, svc, "wf-stopped", wf)
			seedWorkflowRow(t, svc, "wf-revived", wf)
			stopped := instance.NewWithData(fields.Data{Title: "wf-stopped", Status: domain.Stopped, WorkflowID: wf})
			revived := instance.NewWithData(fields.Data{Title: "wf-revived", Status: domain.Active, WorkflowID: wf})
			poller := session.NewReviewQueuePoller(queue.NewReviewQueue(), nil, nil)
			poller.SetInstances([]*instance.Instance{stopped, revived})
			svc.SetPoller(poller)

			if rpc == "archive" {
				_, err := svc.ArchiveWorkflowSessions(t.Context(), connect.NewRequest(&sessionv1.ArchiveWorkflowSessionsRequest{WorkflowId: wf}))
				require.NoError(t, err)
			} else {
				resp, err := svc.DeleteWorkflowFailedSessions(t.Context(), connect.NewRequest(&sessionv1.DeleteWorkflowFailedSessionsRequest{WorkflowId: wf}))
				require.NoError(t, err)
				assert.Equal(t, int32(1), resp.Msg.DeletedCount)
			}

			assert.True(t, archivedInDB(t, svc, "wf-stopped"))
			assert.True(t, stopped.IsArchived())
			assert.False(t, archivedInDB(t, svc, "wf-revived"), "its live instance is Active, so the row must not be archived")
			assert.False(t, revived.IsArchived())
		})
	}
}

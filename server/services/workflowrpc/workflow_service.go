// Package workflowrpc handles the saved-workflow RPCs that SessionService
// delegates to. Scheduling and firing live in server/workflows.
package workflowrpc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/server/workflows"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	entsession "github.com/tstapler/stapler-squad/session/ent/session"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// WorkflowSchedulerInterface is the interface WorkflowService uses to interact with the scheduler.
// Defined in this package to avoid a circular import with server/workflows.
type WorkflowSchedulerInterface interface {
	Reload(ctx context.Context, wf *ent.Workflow) error
	Remove(workflowID string) error
	// FireNow immediately fires a workflow job, returning the created session ID.
	FireNow(ctx context.Context, wf *ent.Workflow, arg string, attachments []string) (string, error)
}

// WorkflowService implements the workflow-related RPCs on SessionService.
type WorkflowService struct {
	repo      stagecfg.WorkflowRepository
	scheduler WorkflowSchedulerInterface
	// storage is used by ArchiveWorkflowSessions and DeleteWorkflowFailedSessions to
	// access the ent client for bulk updates. Wired at construction time.
	storage session.InstanceStore
	// poller is wired after construction via SetPoller, forwarded from SessionService.
	poller *session.ReviewQueuePoller
	// fireEventRepo backs ListTriggerFireEvents (Epic 1.2, Task 1.2.1d). Optional — nil
	// makes the RPC return an empty list rather than erroring, matching this file's
	// other nil-degradation conventions (e.g. ListWorkflows with a nil repo).
	fireEventRepo session.TriggerFireEventRepository
	// eventBus backs WatchWorkflows (workflow_service_events.go). Optional — nil
	// degrades gracefully: publishes become no-ops and WatchWorkflows returns
	// CodeUnavailable, matching backlogsvc/reads/events.go's convention.
	eventBus *events.EventBus
	// attachmentDir bounds RunWorkflow's attachment_paths (see SetAttachmentDir).
	attachmentDir string
}

// NewWorkflowService creates a new WorkflowService.
// storage is required for ArchiveWorkflowSessions / DeleteWorkflowFailedSessions; pass nil
// to disable those RPCs (they will return CodeUnavailable).
func NewWorkflowService(repo stagecfg.WorkflowRepository, scheduler WorkflowSchedulerInterface, storage session.InstanceStore) *WorkflowService {
	return &WorkflowService{repo: repo, scheduler: scheduler, storage: storage}
}

// SetPoller wires the live-instance poller so ArchiveWorkflowSessions can update
// in-memory instance state. Forwarded from SessionService.SetReviewQueuePoller.
func (ws *WorkflowService) SetPoller(p *session.ReviewQueuePoller) {
	ws.poller = p
}

// SetTriggerFireEventRepo wires the trigger-fire audit trail repository used by
// ListTriggerFireEvents. Optional — see fireEventRepo's doc comment.
func (ws *WorkflowService) SetTriggerFireEventRepo(repo session.TriggerFireEventRepository) {
	ws.fireEventRepo = repo
}

// SetEventBus wires the shared event bus backing WatchWorkflows. Optional —
// see eventBus's doc comment.
func (ws *WorkflowService) SetEventBus(bus *events.EventBus) {
	ws.eventBus = bus
}

// publishWorkflowEvent publishes a workflow mutation/run event if an event bus is
// wired. No-op otherwise (matches this file's other nil-degradation conventions).
func (ws *WorkflowService) publishWorkflowEvent(payload *events.WorkflowEventPayload) {
	if ws.eventBus == nil {
		return
	}
	ws.eventBus.Publish(events.NewWorkflowChangedEvent(payload))
}

// entWorkflowToProto converts an ent.Workflow to its proto representation.
func entWorkflowToProto(w *ent.Workflow) *sessionv1.WorkflowProto {
	proto := &sessionv1.WorkflowProto{
		Id:              w.ID.String(),
		Slug:            w.Slug,
		Name:            w.Name,
		Description:     w.Description,
		Command:         w.Command,
		TargetDirectory: w.TargetDirectory,
		InputTemplate:   w.InputTemplate,
		SessionType:     w.SessionType,
		Model:           w.Model,
		AgentType:       w.AgentType,
		CronExpression:  w.CronExpression,
		CronEnabled:     w.CronEnabled,
		Enabled:         w.Enabled,
		CreatedAt:       timestamppb.New(w.CreatedAt),
		UpdatedAt:       timestamppb.New(w.UpdatedAt),
	}
	// Optional retention fields — only set on proto when non-zero (zero = disabled).
	if w.KeepSessions != 0 {
		// #nosec G115 -- w.KeepSessions is populated only from the
		// KeepSessions int32 request field (see CreateWorkflow/UpdateWorkflow
		// below); converting back to int32 cannot overflow.
		v := int32(w.KeepSessions)
		proto.KeepSessions = &v
	}
	if w.ArchiveAfterHours != 0 {
		// #nosec G115 -- w.ArchiveAfterHours is populated only from the
		// ArchiveAfterHours int32 request field; converting back to int32
		// cannot overflow.
		v := int32(w.ArchiveAfterHours)
		proto.ArchiveAfterHours = &v
	}
	// Trigger fields (webhook-triggers Epic 1.1). webhook_secret_encrypted is
	// deliberately never copied onto the proto — never returned in plaintext (or
	// ciphertext) by any RPC.
	proto.TriggerType = w.TriggerType
	proto.GithubRepo = w.GithubRepo
	proto.GithubBranch = w.GithubBranch
	proto.WebhookSlug = w.WebhookSlug
	proto.EventFilter = w.EventFilter
	proto.LabelFilter = w.LabelFilter
	proto.PromptTemplate = w.PromptTemplate
	if w.LastFiredAt != nil {
		proto.LastFiredAt = timestamppb.New(*w.LastFiredAt)
	}
	return proto
}

// validateTriggerTypeFieldConsistency rejects a trigger_type / populated-match-field
// combination that would let a Workflow register as more than one trigger mechanism at
// once — e.g. a row that is simultaneously a valid cron entry AND has a webhook_slug
// set (Task 1.1.1e, pre-mortem P1 #2). Called with the *effective* (already-defaulted
// and, for updates, already-merged-with-the-existing-row) values.
//
// cronEnabled is intentionally NOT checked against triggerType here. Historically
// (webhook-triggers Phase 2/7), the webhook handlers and TriggersPanel toggle reused
// CronEnabled as the generic per-trigger "is this trigger enabled" flag across every
// trigger type, not something exclusive to trigger_type=="cron" — that reuse has since
// been split out into a dedicated Enabled field (see WorkflowProto.enabled's doc
// comment), which the handlers now gate on instead. This function's earlier version
// rejected cron_enabled=true for any non-cron trigger_type, which made it impossible to
// ever enable a webhook/github_push trigger through CreateWorkflow/UpdateWorkflow —
// found via TestCreateWorkflow_WebhookSecret_RoundTripsThroughHMACVerification's real
// end-to-end path; the same "don't couple cron_enabled to trigger_type" reasoning now
// applies equally to Enabled. Dual-registration (the original concern this function
// guards against) is still prevented independently: Scheduler.addCronEntry/Reload only
// ever register a row as a cron entry when BOTH cronEnabled AND triggerType=="cron"
// hold (scheduler.go:222,432), so a cron_enabled=true webhook row can never register as
// a cron entry regardless.
func validateTriggerTypeFieldConsistency(triggerType string, webhookSlug, githubRepo string) error {
	if triggerType != "webhook" && webhookSlug != "" {
		return fmt.Errorf("webhook_slug requires trigger_type=%q, got trigger_type=%q", "webhook", triggerType)
	}
	if triggerType != "github_push" && githubRepo != "" {
		return fmt.Errorf("github_repo requires trigger_type=%q, got trigger_type=%q", "github_push", triggerType)
	}
	return nil
}

// resolveTriggerType applies the same "cron if cron_enabled else manual" default the
// Task 1.1.1d backfill uses, for a request that left trigger_type unspecified — so an
// existing cron-only client that has never heard of trigger_type keeps working exactly
// as before, with a correctly self-consistent row on disk (not one that relies on the
// ent schema's own "manual" column default, which would be wrong for a cron-enabled row).
func resolveTriggerType(triggerType string, cronEnabled bool) string {
	if triggerType != "" {
		return triggerType
	}
	if cronEnabled {
		return "cron"
	}
	return "manual"
}

// encryptWebhookSecret encrypts a plaintext webhook/HMAC shared secret with the same
// machine encryption key decryptWorkflowSecret (webhooktrigger/webhook_trigger_common.go) later
// decrypts with — closing the gap left by Phase 1/2/3, which wrote/read
// WebhookSecretEncrypted only via direct repository calls in tests, never via an RPC
// (Phase 7 follow-up, Task 7.2).
func encryptWebhookSecret(secret string) (string, error) {
	cfg := config.LoadConfig()
	key, err := cfg.GetOrCreateEncryptionKey()
	if err != nil {
		return "", fmt.Errorf("get encryption key: %w", err)
	}
	encrypted, err := domain.EncryptToken(key, secret)
	if err != nil {
		return "", fmt.Errorf("encrypt webhook secret: %w", err)
	}
	return encrypted, nil
}

// CreateWorkflow handles the CreateWorkflow RPC.
func (s *WorkflowService) CreateWorkflow(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateWorkflowRequest],
) (*connect.Response[sessionv1.CreateWorkflowResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow storage not available"))
	}

	// Validate slug.
	if err := workflowengine.ValidateWorkflowSlug(req.Msg.Slug); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// Validate required fields per ADR-9.
	if req.Msg.Name == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	if req.Msg.Command == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("command is required"))
	}
	if req.Msg.TargetDirectory == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("target_directory is required"))
	}
	if err := fsops.ValidateTargetDirectory(req.Msg.TargetDirectory); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if req.Msg.CronExpression != "" {
		if err := workflows.ValidateCronExpression(req.Msg.CronExpression); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid cron expression: %w", err))
		}
	}
	if err := workflows.ValidateModel(req.Msg.Model); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// Trigger-type validation (Task 1.1.1e): resolve trigger_type (defaulting for
	// backward-compat cron-only clients that never send it) and reject any request
	// whose populated match-criteria fields don't match the declared trigger_type.
	triggerType := resolveTriggerType(req.Msg.TriggerType, req.Msg.CronEnabled)
	if err := validateTriggerTypeFieldConsistency(triggerType, req.Msg.WebhookSlug, req.Msg.GithubRepo); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// cron_expression is only meaningful (and required) for an actual cron trigger — a
	// webhook/github_push row with cron_enabled=true (the reused generic "enabled" flag,
	// see validateTriggerTypeFieldConsistency's doc comment) has no cron schedule to
	// validate.
	if triggerType == "cron" && req.Msg.CronEnabled && req.Msg.CronExpression == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			errors.New("cron_expression is required when cron_enabled is true"))
	}

	// Parse-time prompt_template validation (Task 3.1.1b): catch an operator's
	// template typo at save time rather than only surfacing it as a fired_failed
	// TriggerFireEvent the next time this trigger fires.
	if req.Msg.PromptTemplate != "" {
		if err := workflows.ValidatePromptTemplate(req.Msg.PromptTemplate); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	createInput := stagecfg.WorkflowCreateInput{
		Slug:            req.Msg.Slug,
		Name:            req.Msg.Name,
		Description:     req.Msg.Description,
		Command:         req.Msg.Command,
		TargetDirectory: req.Msg.TargetDirectory,
		InputTemplate:   req.Msg.InputTemplate,
		SessionType:     req.Msg.SessionType,
		Model:           req.Msg.Model,
		AgentType:       req.Msg.AgentType,
		CronExpression:  req.Msg.CronExpression,
		CronEnabled:     req.Msg.CronEnabled,
		Enabled:         req.Msg.Enabled, // nil (unset) now correctly falls through to the schema default (true)
		TriggerType:     triggerType,
		GitHubRepo:      req.Msg.GithubRepo,
		GitHubBranch:    req.Msg.GithubBranch,
		WebhookSlug:     req.Msg.WebhookSlug,
		EventFilter:     req.Msg.EventFilter,
		LabelFilter:     req.Msg.LabelFilter,
		PromptTemplate:  req.Msg.PromptTemplate,
	}
	if req.Msg.KeepSessions != nil {
		v := int(*req.Msg.KeepSessions)
		createInput.KeepSessions = &v
	}
	if req.Msg.ArchiveAfterHours != nil {
		v := int(*req.Msg.ArchiveAfterHours)
		createInput.ArchiveAfterHours = &v
	}
	// Write-only webhook secret (Task 7.2): "" means no secret configured, matching
	// webhooktrigger.decryptWorkflowSecret's existing "has no webhook secret configured" error path.
	if req.Msg.WebhookSecret != "" {
		encrypted, err := encryptWebhookSecret(req.Msg.WebhookSecret)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		createInput.WebhookSecretEncrypted = encrypted
	}
	wf, err := s.repo.Create(ctx, createInput)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists,
				fmt.Errorf("workflow with slug %q already exists", req.Msg.Slug))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("create workflow: %w", err))
	}

	// Register cron if enabled.
	if req.Msg.CronEnabled && s.scheduler != nil {
		if reloadErr := s.scheduler.Reload(ctx, wf); reloadErr != nil {
			log.Warn("[WorkflowService] cron schedule registration failed after create",
				"slug", wf.Slug, "err", reloadErr)
			// Workflow persisted; cron will retry on next server start via Start().
		}
	}

	s.publishWorkflowEvent(&events.WorkflowEventPayload{Kind: events.WorkflowChangeCreated, Workflow: wf})

	return connect.NewResponse(&sessionv1.CreateWorkflowResponse{
		Workflow: entWorkflowToProto(wf),
	}), nil
}

// UpdateWorkflow handles the UpdateWorkflow RPC.
func (s *WorkflowService) UpdateWorkflow(
	ctx context.Context,
	req *connect.Request[sessionv1.UpdateWorkflowRequest],
) (*connect.Response[sessionv1.UpdateWorkflowResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow storage not available"))
	}

	id, err := uuid.Parse(req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid workflow id: %w", err))
	}

	// Validate target_directory if being updated.
	if req.Msg.TargetDirectory != nil {
		if err := fsops.ValidateTargetDirectory(*req.Msg.TargetDirectory); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	// Validate cron fields if being updated.
	if req.Msg.CronExpression != nil && *req.Msg.CronExpression != "" {
		if err := workflows.ValidateCronExpression(*req.Msg.CronExpression); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid cron expression: %w", err))
		}
	}
	if req.Msg.Model != nil {
		if err := workflows.ValidateModel(*req.Msg.Model); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	// Trigger-type validation (Task 1.1.1e): UpdateWorkflow is a partial update, so
	// validate the *effective* post-update state — the existing row's values merged
	// with whatever this request is actually changing — not just the request's own
	// (possibly-nil) fields in isolation. Without fetching the existing row first, a
	// request that only changes an unrelated field (e.g. description) could either be
	// spuriously rejected or, worse, let a mismatched combination through unnoticed.
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("workflow %s not found", req.Msg.Id))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get workflow: %w", err))
	}
	effectiveCronEnabled := existing.CronEnabled
	if req.Msg.CronEnabled != nil {
		effectiveCronEnabled = *req.Msg.CronEnabled
	}
	effectiveWebhookSlug := existing.WebhookSlug
	if req.Msg.WebhookSlug != nil {
		effectiveWebhookSlug = *req.Msg.WebhookSlug
	}
	effectiveGitHubRepo := existing.GithubRepo
	if req.Msg.GithubRepo != nil {
		effectiveGitHubRepo = *req.Msg.GithubRepo
	}
	effectiveTriggerType := existing.TriggerType
	if req.Msg.TriggerType != nil {
		effectiveTriggerType = *req.Msg.TriggerType
	}
	effectiveTriggerType = resolveTriggerType(effectiveTriggerType, effectiveCronEnabled)
	if err := validateTriggerTypeFieldConsistency(effectiveTriggerType, effectiveWebhookSlug, effectiveGitHubRepo); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// cron_expression is only required for an actual cron trigger (see CreateWorkflow's
	// identical guard for why this is gated on the *effective* trigger_type rather than
	// cron_enabled alone — cron_enabled doubles as the generic per-trigger enabled flag).
	effectiveCronExpression := existing.CronExpression
	if req.Msg.CronExpression != nil {
		effectiveCronExpression = *req.Msg.CronExpression
	}
	if effectiveTriggerType == "cron" && effectiveCronEnabled && effectiveCronExpression == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			errors.New("cron_expression is required when cron_enabled is true"))
	}

	// Parse-time prompt_template validation (Task 3.1.1b) — same as CreateWorkflow.
	if req.Msg.PromptTemplate != nil && *req.Msg.PromptTemplate != "" {
		if err := workflows.ValidatePromptTemplate(*req.Msg.PromptTemplate); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	update := stagecfg.WorkflowUpdateInput{
		Name:            req.Msg.Name,
		Description:     req.Msg.Description,
		Command:         req.Msg.Command,
		TargetDirectory: req.Msg.TargetDirectory,
		InputTemplate:   req.Msg.InputTemplate,
		SessionType:     req.Msg.SessionType,
		Model:           req.Msg.Model,
		AgentType:       req.Msg.AgentType,
		CronExpression:  req.Msg.CronExpression,
		CronEnabled:     req.Msg.CronEnabled,
		Enabled:         req.Msg.Enabled,
		TriggerType:     &effectiveTriggerType,
		GitHubRepo:      req.Msg.GithubRepo,
		GitHubBranch:    req.Msg.GithubBranch,
		WebhookSlug:     req.Msg.WebhookSlug,
		EventFilter:     req.Msg.EventFilter,
		LabelFilter:     req.Msg.LabelFilter,
		PromptTemplate:  req.Msg.PromptTemplate,
	}
	if req.Msg.KeepSessions != nil {
		v := int(*req.Msg.KeepSessions)
		update.KeepSessions = &v
	}
	if req.Msg.ArchiveAfterHours != nil {
		v := int(*req.Msg.ArchiveAfterHours)
		update.ArchiveAfterHours = &v
	}
	// Write-only webhook secret (Task 7.2): empty/omitted leaves the existing stored
	// secret unchanged (never cleared implicitly) — only a non-empty value rotates it.
	if req.Msg.WebhookSecret != "" {
		encrypted, err := encryptWebhookSecret(req.Msg.WebhookSecret)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		update.WebhookSecretEncrypted = &encrypted
	}

	// Optimistic-concurrency CAS (webhook-triggers verify follow-ups AC9): when the
	// caller supplies expected_updated_at, the write is rejected unless the row's
	// current updated_at still matches what the caller read — mirrors
	// ClaimChainFire's SQL-level CAS (session/backlogstore/chain_fire.go). Omitted (nil) means
	// no precondition, preserving prior single-writer callers' behavior.
	var wf *ent.Workflow
	if req.Msg.ExpectedUpdatedAt != nil {
		wf, err = s.repo.UpdateConditional(ctx, id, update, req.Msg.ExpectedUpdatedAt.AsTime())
	} else {
		wf, err = s.repo.Update(ctx, id, update)
	}
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("workflow %s not found", req.Msg.Id))
		}
		if errors.Is(err, domain.ErrPreconditionFailed) {
			return nil, connect.NewError(connect.CodeAborted, fmt.Errorf("workflow %s was changed concurrently, reload and retry", req.Msg.Id))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("update workflow: %w", err))
	}

	// Reload cron entry (will add or remove based on cron_enabled).
	if s.scheduler != nil {
		if reloadErr := s.scheduler.Reload(ctx, wf); reloadErr != nil {
			log.Warn("[WorkflowService] cron schedule registration failed after update",
				"slug", wf.Slug, "err", reloadErr)
			// Workflow persisted; cron will retry on next server start via Start().
		}
	}

	s.publishWorkflowEvent(&events.WorkflowEventPayload{Kind: events.WorkflowChangeUpdated, Workflow: wf})

	return connect.NewResponse(&sessionv1.UpdateWorkflowResponse{
		Workflow: entWorkflowToProto(wf),
	}), nil
}

// DeleteWorkflow handles the DeleteWorkflow RPC.
func (s *WorkflowService) DeleteWorkflow(
	ctx context.Context,
	req *connect.Request[sessionv1.DeleteWorkflowRequest],
) (*connect.Response[sessionv1.DeleteWorkflowResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow storage not available"))
	}

	id, err := uuid.Parse(req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid workflow id: %w", err))
	}

	if err := s.repo.Delete(ctx, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("workflow %s not found", req.Msg.Id))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete workflow: %w", err))
	}

	// Remove from cron scheduler.
	if s.scheduler != nil {
		_ = s.scheduler.Remove(req.Msg.Id)
	}

	s.publishWorkflowEvent(&events.WorkflowEventPayload{Kind: events.WorkflowChangeDeleted, WorkflowID: req.Msg.Id})

	return connect.NewResponse(&sessionv1.DeleteWorkflowResponse{}), nil
}

// ListWorkflows handles the ListWorkflows RPC.
func (s *WorkflowService) ListWorkflows(
	ctx context.Context,
	req *connect.Request[sessionv1.ListWorkflowsRequest],
) (*connect.Response[sessionv1.ListWorkflowsResponse], error) {
	if s.repo == nil {
		return connect.NewResponse(&sessionv1.ListWorkflowsResponse{
			Workflows: []*sessionv1.WorkflowProto{},
		}), nil
	}

	wfs, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list workflows: %w", err))
	}

	protos := make([]*sessionv1.WorkflowProto, len(wfs))
	for i, wf := range wfs {
		protos[i] = entWorkflowToProto(wf)
	}

	return connect.NewResponse(&sessionv1.ListWorkflowsResponse{
		Workflows: protos,
	}), nil
}

// RunWorkflow handles the RunWorkflow RPC.
// Delegates to scheduler.FireNow to avoid circular dependency with SessionService.
func (s *WorkflowService) RunWorkflow(
	ctx context.Context,
	req *connect.Request[sessionv1.RunWorkflowRequest],
) (*connect.Response[sessionv1.RunWorkflowResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow storage not available"))
	}
	if s.scheduler == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workflow scheduler not available"))
	}

	id, err := uuid.Parse(req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid workflow id: %w", err))
	}

	wf, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("workflow %s not found", req.Msg.Id))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get workflow: %w", err))
	}

	attachments, err := s.validateAttachmentPaths(req.Msg.AttachmentPaths)
	if err != nil {
		return nil, err
	}

	sessionID, err := s.scheduler.FireNow(ctx, wf, req.Msg.Arg, attachments)
	if err != nil {
		code := connect.CodeInternal
		if connect.CodeOf(err) == connect.CodeAlreadyExists {
			code = connect.CodeAlreadyExists
		}
		return nil, connect.NewError(code, fmt.Errorf("run workflow: %w", err))
	}

	s.publishWorkflowEvent(&events.WorkflowEventPayload{
		Kind:       events.WorkflowChangeRun,
		WorkflowID: req.Msg.Id,
		SessionID:  sessionID,
	})

	return connect.NewResponse(&sessionv1.RunWorkflowResponse{
		SessionId: sessionID,
	}), nil
}

// +api: workflow:list-trigger-fire-events
// ListTriggerFireEvents returns the trigger-fire audit trail for a workflow, newest
// first (Epic 1.2, Task 1.2.1d). Query-only, shipped ahead of the Phase 7 UI so
// existing cron-workflow users can observe fired_failed rejections from the Epic 1.3
// admission-gate fix.
func (s *WorkflowService) ListTriggerFireEvents(
	ctx context.Context,
	req *connect.Request[sessionv1.ListTriggerFireEventsRequest],
) (*connect.Response[sessionv1.ListTriggerFireEventsResponse], error) {
	if s.fireEventRepo == nil {
		return connect.NewResponse(&sessionv1.ListTriggerFireEventsResponse{
			Events: []*sessionv1.TriggerFireEventProto{},
		}), nil
	}
	if req.Msg.WorkflowId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workflow_id is required"))
	}
	workflowID, err := uuid.Parse(req.Msg.WorkflowId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid workflow_id: %w", err))
	}

	events, err := s.fireEventRepo.ListByWorkflow(ctx, workflowID, int(req.Msg.Limit))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list trigger fire events: %w", err))
	}

	protos := make([]*sessionv1.TriggerFireEventProto, len(events))
	for i, ev := range events {
		p := &sessionv1.TriggerFireEventProto{
			Id:           ev.ID.String(),
			Outcome:      ev.Outcome,
			DeliveryId:   ev.DeliveryID,
			SessionId:    ev.SessionID,
			ErrorMessage: ev.ErrorMessage,
			CreatedAt:    timestamppb.New(ev.CreatedAt),
		}
		if ev.WorkflowID != nil {
			p.WorkflowId = ev.WorkflowID.String()
		}
		protos[i] = p
	}

	return connect.NewResponse(&sessionv1.ListTriggerFireEventsResponse{
		Events: protos,
	}), nil
}

// archiveInstanceTimeout bounds each per-instance actor round-trip in
// archiveMatchingInstances, mirroring the 2s budget review_queue_poller.go uses
// for its own sendCtx calls.
const archiveInstanceTimeout = 2 * time.Second

// archiveMatchingInstances marks the eligible in-memory instances of workflowID archived;
// eligible mirrors the calling RPC's DB predicate.
//
// The CAS in SetArchivedAtIfNilCtx makes the ArchivedAt write idempotent — it
// does not make the whole check atomic: the status predicates below run on the
// caller's goroutine, so an instance that turns Active mid-round-trip is still
// archived while Active. That residual is by design, and is repaired by the
// load-time self-heal in fromInstanceData (see ADR-001,
// superseded-rework-session-retirement).
func archiveMatchingInstances(ctx context.Context, instances []*instance.Instance, workflowID string, now time.Time, eligible func(*instance.Instance) bool) {
	for _, inst := range instances {
		if inst == nil {
			continue
		}
		snap := inst.Snapshot()
		if snap.WorkflowID != workflowID || snap.ArchivedAt != nil || !eligible(inst) {
			continue
		}
		// Actor-routed, not a raw field write: IsArchived() reads the published
		// snapshot, so a bare inst.ArchivedAt = &now stays invisible to every
		// guard (ADR-001). Bounded per instance so one busy actor cannot stall
		// this RPC.
		archiveCtx, cancel := context.WithTimeout(ctx, archiveInstanceTimeout)
		_, err := inst.SetArchivedAtIfNilCtx(archiveCtx, now)
		cancel()
		if err != nil {
			log.Warn("[WorkflowService] in-memory archive timed out; DB row is already archived",
				"session", snap.Title, "workflow_id", workflowID, "err", err)
		}
	}
}

// +api: session:archive-workflow-sessions
// ArchiveWorkflowSessions archives all non-active sessions for a given workflow.
// Active, Creating, and Paused sessions are silently skipped.
// Extracted from SessionService per ADR-001.
func (ws *WorkflowService) ArchiveWorkflowSessions(
	ctx context.Context,
	req *connect.Request[sessionv1.ArchiveWorkflowSessionsRequest],
) (*connect.Response[sessionv1.ArchiveWorkflowSessionsResponse], error) {
	if req.Msg.WorkflowId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("workflow_id is required"))
	}

	// Get the ent client via the concrete storage implementation.
	concreteStorage, ok := ws.storage.(*session.Storage)
	if !ok || concreteStorage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("bulk archive requires ent-backed storage"))
	}
	entClient := concreteStorage.GetEntClient()
	if entClient == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("bulk archive requires ent client"))
	}

	// Query all non-active, non-archived sessions for this workflow.
	// Status guard: use Go-layer DB values (Creating=0, Active=1, Paused=2), NOT proto wire values.
	now := time.Now()
	updated, err := entClient.Session.Update().
		Where(
			entsession.WorkflowID(req.Msg.WorkflowId),
			entsession.ArchivedAtIsNil(),
			entsession.StatusNotIn(int(domain.Active), int(domain.Creating), int(domain.Paused)),
		).
		SetArchivedAt(now).
		Save(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("bulk archive workflow sessions: %w", err))
	}

	// Update in-memory instances for any that are still in the poller.
	if ws.poller != nil {
		archiveMatchingInstances(ctx, ws.poller.GetInstances(), req.Msg.WorkflowId, now, func(i *instance.Instance) bool { return !i.IsActive() && !i.IsCreating() && !i.IsPaused() })
	}

	log.Info("[WorkflowService] ArchiveWorkflowSessions completed",
		"workflow_id", req.Msg.WorkflowId, "archived_count", updated)

	// #nosec G115 -- updated is an ent bulk-update row count bounded by the
	// local sessions table size, far below int32 range.
	return connect.NewResponse(&sessionv1.ArchiveWorkflowSessionsResponse{
		ArchivedCount: int32(updated),
	}), nil
}

// +api: session:delete-workflow-failed-sessions
// DeleteWorkflowFailedSessions archives (soft-deletes) sessions that appear to have
// failed — Stopped sessions with no meaningful terminal output for the given workflow.
// Extracted from SessionService per ADR-001.
func (ws *WorkflowService) DeleteWorkflowFailedSessions(
	ctx context.Context,
	req *connect.Request[sessionv1.DeleteWorkflowFailedSessionsRequest],
) (*connect.Response[sessionv1.DeleteWorkflowFailedSessionsResponse], error) {
	if req.Msg.WorkflowId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("workflow_id is required"))
	}

	concreteStorage, ok := ws.storage.(*session.Storage)
	if !ok || concreteStorage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("bulk delete requires ent-backed storage"))
	}
	entClient := concreteStorage.GetEntClient()
	if entClient == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("bulk delete requires ent client"))
	}

	// "Failed" = Stopped sessions with no meaningful output.
	// last_meaningful_output IS NULL indicates the session never produced useful work.
	now := time.Now()
	updated, err := entClient.Session.Update().
		Where(
			entsession.WorkflowID(req.Msg.WorkflowId),
			entsession.StatusIn(int(domain.Stopped)),
			entsession.ArchivedAtIsNil(),
			entsession.LastMeaningfulOutputIsNil(),
		).
		SetArchivedAt(now).
		Save(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("delete workflow failed sessions: %w", err))
	}

	if ws.poller != nil { // live instances must see the archive too (ADR-001 guards read IsArchived)
		archiveMatchingInstances(ctx, ws.poller.GetInstances(), req.Msg.WorkflowId, now, func(i *instance.Instance) bool { return i.IsStopped() && i.LastMeaningfulOutputTime().IsZero() })
	}
	log.Info("[WorkflowService] DeleteWorkflowFailedSessions completed",
		"workflow_id", req.Msg.WorkflowId, "archived_count", updated)

	// #nosec G115 -- updated is an ent bulk-update row count bounded by the
	// local sessions table size, far below int32 range.
	return connect.NewResponse(&sessionv1.DeleteWorkflowFailedSessionsResponse{
		DeletedCount: int32(updated),
	}), nil
}

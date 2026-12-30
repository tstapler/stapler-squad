package backlogsvc

// backlog_service_lifecycle.go — state-mutation RPC handlers for BacklogService.
// These handlers create, update, archive, delete, or transition backlog items and sources.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogkernel"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogproto"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/backlogaux"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/markerstore"
	"github.com/tstapler/stapler-squad/session/pipelinemode"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/terminalstate"
)

// resolveStuckOnManualTransition immediately resolves the durable stuck
// reasons that a manual TransitionBacklogItemStatus call makes obsolete,
// rather than waiting for the self-heal sweep's next tick (Task 2.1.5b —
// "manual re-review/transition"). Best-effort: errors are logged, never
// returned. Mirrors (but does not replace) the reconcile self-heal sweep in
// session/backlog_lifecycle.go, which remains the correctness backstop for
// any transition path this handler doesn't cover.
func resolveStuckOnManualTransition(ctx context.Context, storage *session.Storage, itemID string, to domain.BacklogStatus) {
	if storage == nil {
		return
	}
	var reasons []domain.StuckReason
	switch to {
	case domain.BacklogStatusInProgress:
		// Leaving review/pr_pending for rework — the cap-hit and
		// review-abandonment conditions no longer apply.
		reasons = []domain.StuckReason{domain.StuckReasonReworkCap, domain.StuckReasonAbandonedReview}
	case domain.BacklogStatusDone, domain.BacklogStatusArchived:
		// Terminal — every reason is obsolete.
		reasons = domain.AllStuckReasons
	case domain.BacklogStatusPRPending:
		reasons = []domain.StuckReason{domain.StuckReasonAbandonedReview, domain.StuckReasonStaleWork}
	default:
		// A custom stage (or any other built-in not listed above) falls here:
		// no stuck reasons are known to be obsolete for it, so none are
		// cleared — correct fail-safe per the "BacklogStatus becomes the open
		// stage-slug type" decision (Epic 2.1, Story 2.1.3e), not merely
		// non-crashing. A future reason<->stage mapping for custom stages is
		// an explicit opt-in, not something this default should guess at.
		return
	}
	for _, reason := range reasons {
		if _, err := storage.ResolveStuck(ctx, itemID, reason); err != nil {
			log.WarningLog().Printf("[TransitionBacklogItemStatus] ResolveStuck(%s) item=%s: %v", reason, itemID, err)
		}
	}
}

// encryptAndMergeToken produces a token config JSON string suitable for storage.
// If key is non-nil the token is AES-GCM encrypted and the result is
// `{"token":"<ciphertext>","encrypted":true}`. Otherwise the token is stored
// unencrypted (backwards-compat). The returned string can be stored as-is when
// the existing config is empty. When existingConfig is non-empty the token JSON
// is merged into it (token fields win). Returns the merged JSON or an error.
func encryptAndMergeToken(cfg *config.Config, token, existingConfig string) (string, error) {
	var tokenJSON string
	if cfg != nil {
		key, err := cfg.GetOrCreateEncryptionKey()
		if err != nil {
			return "", fmt.Errorf("get encryption key: %w", err)
		}
		encrypted, err := domain.EncryptToken(key, token)
		if err != nil {
			return "", fmt.Errorf("encrypt token: %w", err)
		}
		tokenJSON = fmt.Sprintf(`{"token":%q,"encrypted":true}`, encrypted)
	} else {
		// No config available; store unencrypted (backwards compatibility).
		tokenJSON = fmt.Sprintf(`{"token":%q}`, token)
	}

	if existingConfig == "" {
		return tokenJSON, nil
	}

	// Merge token fields into the existing config JSON.
	var cfgMap map[string]interface{}
	if err := json.Unmarshal([]byte(existingConfig), &cfgMap); err != nil {
		return "", fmt.Errorf("unmarshal existing config: %w", err)
	}
	var tokMap map[string]interface{}
	if err := json.Unmarshal([]byte(tokenJSON), &tokMap); err != nil {
		return "", fmt.Errorf("unmarshal token json: %w", err)
	}
	for k, v := range tokMap {
		cfgMap[k] = v
	}
	merged, err := json.Marshal(cfgMap)
	if err != nil {
		return "", fmt.Errorf("marshal merged config: %w", err)
	}
	return string(merged), nil
}

// checkNoNewWaivers is the early, user-facing error for a rewrite that introduces a waiver; the
// repository re-checks authoritatively inside its transaction and carries existing waivers
// forward by criterion text, so nothing here rewrites the list.
func checkNoNewWaivers(incoming, existing domain.AcCriteriaJSON) error {
	if incoming == "" {
		return nil
	}
	return backlogaux.CheckNoNewAcWaivers(existing, incoming)
}

// acCriteriaToJSON serializes proto AcCriterion slice to JSON string for storage.
func acCriteriaToJSON(protoAC []*sessionv1.AcCriterion) (domain.AcCriteriaJSON, error) {
	if len(protoAC) == 0 {
		return "", nil
	}
	criteria := make([]domain.AcCriterion, len(protoAC))
	for i, c := range protoAC {
		criteria[i] = domain.AcCriterion{
			Index:  int(c.Index),
			Text:   c.Text,
			Status: domain.AcStatus(c.Status),

			WaiverReason: c.WaiverReason,
			WaivedBy:     c.WaivedBy,
			WaivedAt:     c.WaivedAt,
		}
	}
	b, err := json.Marshal(criteria)
	if err != nil {
		return "", err
	}
	return domain.AcCriteriaJSON(b), nil
}

// defaultPipelineModeForNewItem resolves the pipeline_mode value a brand-new
// item should be created with. requested is CreateBacklogItemRequest's raw
// *string field: nil means the caller omitted pipeline_mode entirely (every
// non-UI caller — BacklogItemForm.tsx always sends the field, even as ""; see
// project_plans/backlog-sdd-default-pipeline/research/expressiveness-and-
// design.md §4), and is the only case this function ever overrides. Any
// explicit value — including an explicit empty string — is always respected
// verbatim, so this never overrides a caller's deliberate choice to use the
// flat default pipeline.
//
// Reads the flag via a fresh config.LoadConfig() rather than s.cfg, matching
// every other live feature-flag read in this codebase (server/server.go's
// interceptor, session/display/vnc.go, session/display/cdp.go) — a flag
// toggled via UpdateFeatureFlag persists through its own LoadConfig/SaveConfig
// round-trip, not through BacklogService's constructor-injected cfg pointer.
// Only ever runs at item creation, so it can never retroactively change an
// already-created item's stored pipeline_mode.
func (s *BacklogService) defaultPipelineModeForNewItem(requested *string) string {
	if requested != nil {
		return *requested
	}
	if !flagsvc.SddDefaultPipelineEnabled(s.flags) {
		return ""
	}
	return pipelinemode.DefaultSDDPipelineModeSlug
}

// --- CreateBacklogItem ---

// CreateBacklogItem adds a new item to the backlog.
// +api: backlog:create-item
func (s *BacklogService) CreateBacklogItem(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateBacklogItemRequest],
) (*connect.Response[sessionv1.CreateBacklogItemResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if req.Msg.Title == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("title is required"))
	}
	if err := requireOwnerToSkipPlanDecision(ctx, req.Msg.SkipPlanning, req.Msg.AutoApprovePlan); err != nil {
		return nil, err
	}
	category := ""
	if req.Msg.Category != nil {
		category = *req.Msg.Category
	}
	if !instance.IsValidBacklogCategory(category) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid category %q", category))
	}

	acJSON, err := acCriteriaToJSON(req.Msg.AcceptanceCriteria)
	if err == nil {
		err = checkNoNewWaivers(acJSON, "")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid acceptance_criteria: %w", err))
	}

	priority := int(req.Msg.Priority)
	if priority == 0 {
		priority = domain.DefaultBacklogPriority
	}

	repoPath, err := s.resolveRepoPathInput(req.Msg.RepoPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	var baseBranch string
	if req.Msg.BaseBranch != nil {
		baseBranch = *req.Msg.BaseBranch
	}

	var externalURL string
	if req.Msg.ExternalUrl != nil {
		externalURL = *req.Msg.ExternalUrl
	}
	gate, claimErr := s.gateOnClaim(ctx, preCreateClaimCheck{
		ExternalURL: externalURL,
		Override:    req.Msg.OverrideClaim,
		Reason:      req.Msg.OverrideReason,
		LogPrefix:   "nl_create",
	})
	if claimErr != nil {
		return nil, claimErr
	}
	if gate.Claimed != nil {
		return connect.NewResponse(&sessionv1.CreateBacklogItemResponse{AlreadyClaimedElsewhere: gate.Claimed}), nil
	}

	data := backlogdto.BacklogItemData{
		Title:                  req.Msg.Title,
		Description:            req.Msg.Description,
		ExternalURL:            externalURL,
		AcceptanceCriteria:     acJSON,
		Priority:               priority,
		Status:                 string(domain.BacklogStatusIdea),
		RepoPath:               repoPath,
		BaseBranch:             baseBranch,
		SkipReviewGate:         req.Msg.SkipReviewGate,
		SkipPlanning:           req.Msg.SkipPlanning,
		AutoSpawnSession:       req.Msg.AutoSpawnSession,
		AutoCreatePR:           req.Msg.AutoCreatePr,
		AutoApprovePlan:        req.Msg.AutoApprovePlan,
		PipelineMode:           s.defaultPipelineModeForNewItem(req.Msg.PipelineMode),
		Category:               category,
		Notes:                  req.Msg.Notes,
		CostBudgetThresholdUsd: req.Msg.CostBudgetThresholdUsd,
		ItemType:               req.Msg.ItemType,
		EpicConcurrencyCap:     int(req.Msg.EpicConcurrencyCap),
		EpicBudgetTokens:       req.Msg.EpicBudgetTokens,
	}
	if data.ItemType != "" {
		if err := refuseAgentSession(ctx, req.Header(), req.Peer().Addr, "create an epic"); err != nil {
			return nil, err
		}
	}
	if err := s.NormalizeEpicItem(ctx, &data); err != nil {
		return nil, connect.NewError(epicErrorCode(err), err)
	}

	created, err := s.storage.CreateBacklogItem(ctx, data)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create backlog item: %w", err))
	}

	triageTriggered := s.MaybeTriggerTriage(ctx, created.ID, req.Msg.SkipTriage, created.RepoPath)

	return connect.NewResponse(&sessionv1.CreateBacklogItemResponse{
		Item:            backlogproto.BacklogItemToProto(created, s.engine, s.buildCostLookup()),
		TriageTriggered: triageTriggered,
	}), nil
}

// requireOwnerToSkipPlanDecision refuses a caller that turns on a flag which bypasses the
// owner's plan decision, unless it is the signed-in owner.
func requireOwnerToSkipPlanDecision(ctx context.Context, skipPlanning, autoApprovePlan bool) error {
	if !skipPlanning && !autoApprovePlan {
		return nil
	}
	return middleware.RequireOwner(ctx)
}

// --- UpdateBacklogItem ---

// UpdateBacklogItem modifies the properties of an existing backlog item.
// +api: backlog:update-item
func (s *BacklogService) UpdateBacklogItem(
	ctx context.Context,
	req *connect.Request[sessionv1.UpdateBacklogItemRequest],
) (*connect.Response[sessionv1.UpdateBacklogItemResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	acJSON, err := acCriteriaToJSON(req.Msg.AcceptanceCriteria)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid acceptance_criteria: %w", err))
	}

	// Loaded once, up front: needed both to value-diff Title/Description/Priority
	// against the request (see touchedFields below — a presence-only check would
	// falsely mark them user-modified on nearly every edit, since the only
	// frontend edit form always resubmits the current title verbatim) and to
	// merge into the existing UserModifiedFields raw string.
	existing, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if ent.IsNotFound(err) || errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to load backlog item: %w", err))
	}
	// The edit form resubmits current values, so only a false->true change counts.
	if err = requireOwnerToSkipPlanDecision(ctx,
		req.Msg.SkipPlanning && !existing.SkipPlanning,
		req.Msg.AutoApprovePlan && !existing.AutoApprovePlan); err != nil {
		return nil, err
	}

	ctx = domain.WithAcActor(ctx, acActorFromRequest(ctx, req.Header(), req.Peer().Addr))
	if err = checkNoNewWaivers(acJSON, existing.AcceptanceCriteria); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid acceptance_criteria: %w", err))
	}

	update := backlogdto.BacklogItemUpdate{}
	if req.Msg.Title != "" {
		title := req.Msg.Title
		update.Title = &title
	}
	if req.Msg.Description != "" {
		desc := req.Msg.Description
		update.Description = &desc
	}
	if acJSON != "" {
		update.AcceptanceCriteria = &acJSON
	}
	if req.Msg.Priority != 0 {
		prio := int(req.Msg.Priority)
		update.Priority = &prio
	}

	// touchedFields is a VALUE-DIFF against the existing item's current values,
	// not a bare presence check — see plan.md Epic 0.3 Task 0.3.2b's pre-mortem
	// P1 #2 correction. The only frontend edit form always resubmits the
	// current Title verbatim regardless of which field the user actually
	// changed, so a presence-only check would falsely mark Title as
	// user-modified on nearly every edit.
	var touchedFields []string
	if req.Msg.Title != "" && req.Msg.Title != existing.Title {
		touchedFields = append(touchedFields, "title")
	}
	if req.Msg.Description != "" && req.Msg.Description != existing.Description {
		touchedFields = append(touchedFields, "description")
	}
	if req.Msg.Priority != 0 && int(req.Msg.Priority) != existing.Priority {
		touchedFields = append(touchedFields, "priority")
	}
	if len(touchedFields) > 0 {
		merged, mergeErr := domain.MergeUserModifiedFields(existing.UserModifiedFields, touchedFields...)
		if mergeErr != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to merge user modified fields: %w", mergeErr))
		}
		update.UserModifiedFields = &merged
	}
	if req.Msg.RepoPath != "" {
		rp, resolveErr := s.resolveRepoPathInput(req.Msg.RepoPath)
		if resolveErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, resolveErr)
		}
		update.RepoPath = &rp
	}
	skipRG := req.Msg.SkipReviewGate
	update.SkipReviewGate = &skipRG
	skipP := req.Msg.SkipPlanning
	update.SkipPlanning = &skipP
	autoSpawn := req.Msg.AutoSpawnSession
	update.AutoSpawnSession = &autoSpawn
	autoCreatePR := req.Msg.AutoCreatePr
	update.AutoCreatePR = &autoCreatePR
	autoApprovePlan := req.Msg.AutoApprovePlan
	update.AutoApprovePlan = &autoApprovePlan
	// PipelineMode is presence-gated (optional string on the wire): only set
	// update.PipelineMode when the field was explicitly present on the
	// request, so an omitted pipeline_mode never clobbers the item's existing
	// mode back to "". This is deliberately NOT an unconditional wrap like
	// SkipReviewGate/SkipPlanning/AutoSpawnSession above — see Story 1.4.4.
	if req.Msg.PipelineMode != nil {
		update.PipelineMode = req.Msg.PipelineMode
	}
	// Category is presence-gated the same way as PipelineMode above: only set
	// update.Category when the field was explicitly present on the request,
	// so an omitted category never clobbers the item's existing category back
	// to "" (uncategorized).
	if req.Msg.Category != nil {
		if !instance.IsValidBacklogCategory(*req.Msg.Category) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid category %q", *req.Msg.Category))
		}
		update.Category = req.Msg.Category
	}
	// BaseBranch is presence-gated the same way as Category above: only set
	// update.BaseBranch when the field was explicitly present on the request,
	// so an omitted base_branch never clobbers the item's existing override.
	if req.Msg.BaseBranch != nil {
		update.BaseBranch = req.Msg.BaseBranch
	}
	// ReworkCapOverride is presence-gated the same way as PipelineMode above:
	// only set when the client explicitly sent it, so an omitted field never
	// clobbers the item's existing override back to "unlimited" (0).
	if req.Msg.ReworkCapOverride != nil {
		override := int(*req.Msg.ReworkCapOverride)
		update.ReworkCapOverride = &override
	}
	// CostBudgetThresholdUsd is presence-gated the same way as ReworkCapOverride
	// above: only set when the client explicitly sent it, so an omitted field
	// never clobbers the item's existing threshold.
	if req.Msg.CostBudgetThresholdUsd != nil {
		update.CostBudgetThresholdUsd = req.Msg.CostBudgetThresholdUsd
	}
	if req.Msg.Notes != "" {
		notes := req.Msg.Notes
		update.Notes = &notes
	}

	// pr_url/pr_number are presence-gated and must be set together — this is
	// the manual "associate an existing PR after the fact" escape hatch, for
	// items whose real fix landed via an out-of-band worktree with no
	// item_sessions link (so report_pr_created was never callable for them).
	// Validated up front, before any write, so a bad pair never lands a
	// partial update.
	if (req.Msg.PrUrl != nil) != (req.Msg.PrNumber != nil) {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("pr_url and pr_number must both be set or both be unset"))
	}
	var associatePR bool
	var prURL string
	var prNumber int
	if req.Msg.PrUrl != nil && req.Msg.PrNumber != nil {
		associatePR = true
		prURL = *req.Msg.PrUrl
		prNumber = int(*req.Msg.PrNumber)
		// Same cheap, no-network cross-check reportPRCreated does
		// (server/mcp/backlogtools/tools_backlog.go) before ever touching storage: a
		// typo'd URL/number pair fails fast here.
		//
		// Known, deliberately-scoped-out gap (code review, security pass):
		// unlike reportPRCreated, this manual path does not verify pr_url's
		// owner/repo matches the item's own repo, nor call GitHub to
		// confirm the PR exists — an operator could associate a PR from an
		// unrelated project, and the automated ReconcilePRPending sweep
		// would then walk the item to "done" on that unrelated PR's merge.
		// A live GitHub check was already explicitly scoped out of v1
		// (pitfalls.md §3 — the branch-match check the agent path can do,
		// but this out-of-band, no-session path structurally cannot). A
		// local repo-name cross-check would close part of this without a
		// network call, but is new capability (resolving the item's git
		// remote), not a quick fix — tracked as a follow-up.
		ref, parseErr := repopath.ParseGitHubURL(prURL)
		if parseErr != nil || ref.Type != repopath.GitHubRefTypePR {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				fmt.Errorf("pr_url is not a recognizable GitHub PR URL: %v", parseErr))
		}
		if ref.PRNumber != prNumber {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				fmt.Errorf("pr_url references PR #%d but pr_number=%d was given — these must match", ref.PRNumber, prNumber))
		}
	}

	var precondition *backlogdto.BacklogItemPrecondition
	if req.Msg.ExpectedStatus != "" || req.Msg.ExpectedUpdatedAt != nil {
		precondition = &backlogdto.BacklogItemPrecondition{
			ExpectedStatus: req.Msg.ExpectedStatus,
		}
		if req.Msg.ExpectedUpdatedAt != nil {
			t := req.Msg.ExpectedUpdatedAt.AsTime()
			precondition.ExpectedUpdatedAt = &t
		}
	}

	updated, err := s.storage.UpdateBacklogItem(ctx, req.Msg.ItemId, update, precondition)
	var clearedWaivers []domain.AcCriterion
	if updated != nil {
		clearedWaivers = updated.ClearedAcWaivers
	}
	if err != nil {
		if errors.Is(err, domain.ErrPreconditionFailed) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		if ent.IsNotFound(err) || errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update backlog item: %w", err))
	}

	if update.RepoPath != nil && *update.RepoPath != existing.RepoPath {
		s.clearDequeueSpawnFailure(ctx, req.Msg.ItemId) // the likely cause was just fixed
	}

	prAssociation := sessionv1.PrAssociationResult_PR_ASSOCIATION_RESULT_UNSPECIFIED
	if associatePR {
		prAssociation = prAssociationOutcome(updated, prNumber)
		// Routed through the shared primary-write path — not a hand-rolled
		// field write — so the status transition (review -> pr_pending) and
		// the PR fields land as one atomic UPDATE, same as report_pr_created.
		// A split write here would reopen the BUG-040 pr_pending_no_pr class
		// of bug (session/storage.go's SetBacklogItemPRAndTransition doc
		// comment). That atomicity is scoped to THIS write alone, not the
		// whole request: this is a second, separate write from the general
		// field update above (own precondition, own failure mode) — if a
		// caller combines regular field changes with pr_url/pr_number and
		// this second write fails, the first write's changes stay
		// committed (no rollback). Today's only caller (ManualOverrideSection)
		// never combines them meaningfully (its non-PR fields are
		// currentFlags()'s idempotent no-ops), so this has no live impact,
		// but a future caller relying on whole-request atomicity across
		// both would be surprised — flagged in code review, not silently
		// left unstated.
		// nil guard: this RPC never calls GitHub (see the scoped-out-gap
		// comment above) and so has no way to verify override_reason/merged
		// state/author for a reassignment. SetBacklogItemPRAndTransition
		// centrally enforces that a nil guard cannot reassign an
		// already-pr_pending item to a different PR — this operator path
		// still supports first-time association (review -> pr_pending) and
		// the idempotent same-PR-number no-op, same as before this change;
		// it can no longer silently swap an already-tracked PR (including a
		// merged one) with zero verification.
		note := fmt.Sprintf("Manually associated with PR #%d by operator", prNumber)
		setErr := s.storage.GatedSetPRAndTransition(ctx, backlogdto.TransitionRequest{
			Caller:      domain.CallerOperatorPRAssociation,
			Observed:    updated,
			TriggeredBy: instance.TriggeredByUser,
		}, backlogdto.PRAssociation{URL: prURL, Number: prNumber, Summary: note, Source: domain.AttachSourceManual})
		if setErr != nil {
			if isTransitionDenial(setErr) {
				return nil, transitionConnectError(setErr, req.Msg.ItemId, "associate PR")
			}
			if errors.Is(setErr, backlogdto.ErrPRReassignmentNotAllowed) {
				return nil, connect.NewError(connect.CodeFailedPrecondition,
					fmt.Errorf("cannot associate PR: item %q already has PR #%d tracked (status pr_pending) — this manual override endpoint does not support reassigning an already-tracked PR to a different one (no GitHub verification is performed here); use report_pr_created from a work session instead: %w", req.Msg.ItemId, updated.PrNumber, setErr))
			}
			if errors.Is(setErr, domain.ErrPreconditionFailed) {
				current, reloadErr := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
				status := "unknown"
				if reloadErr == nil && current != nil {
					status = current.Status
				}
				return nil, connect.NewError(connect.CodeFailedPrecondition,
					fmt.Errorf("cannot associate PR: item must be in %q or %q status to link a PR, but is currently %q", domain.BacklogStatusReview, domain.BacklogStatusPRPending, status))
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to associate PR: %w", setErr))
		}
		reloaded, reloadErr := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
		if reloadErr != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item after PR association: %w", reloadErr))
		}
		updated = reloaded
		s.notifyManualOverride(updated.ID, updated.Title, fmt.Sprintf("PR #%d (%s) manually linked by operator — item moved to pr_pending.", prNumber, prURL))
	}

	return connect.NewResponse(&sessionv1.UpdateBacklogItemResponse{
		Item:           backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup()),
		PrAssociation:  prAssociation,
		ClearedWaivers: backlogproto.AcCriteriaToProto(clearedWaivers),
	}), nil
}

// prAssociationOutcome says what the PR association write will do, read from the
// item as it stood before the write: pr_pending on the same PR number is the
// idempotent no-op (setPRAndTransition), anything else that succeeds is a first
// link from review. Failures never reach a response, so they need no value.
func prAssociationOutcome(before *backlogdto.BacklogItemData, prNumber int) sessionv1.PrAssociationResult {
	if before.Status == string(domain.BacklogStatusPRPending) && before.PrNumber == prNumber {
		return sessionv1.PrAssociationResult_PR_ASSOCIATION_RESULT_ALREADY_TRACKED
	}
	return sessionv1.PrAssociationResult_PR_ASSOCIATION_RESULT_LINKED_AND_MOVED
}

// --- ArchiveBacklogItem ---

// ArchiveBacklogItem soft-deletes an item by setting its archived_at timestamp.
// +api: backlog:archive-item
func (s *BacklogService) ArchiveBacklogItem(
	ctx context.Context,
	req *connect.Request[sessionv1.ArchiveBacklogItemRequest],
) (*connect.Response[sessionv1.ArchiveBacklogItemResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	// The gate decides first; work branches are then pushed before the write so
	// changes are durable. A denied archive pushes nothing and cleans up nothing.
	archived, err := s.storage.GatedArchive(ctx, backlogdto.TransitionRequest{
		Caller:      domain.CallerOperatorArchiveRPC,
		ItemID:      req.Msg.ItemId,
		TriggeredBy: instance.TriggeredByUser,
		BeforeCommit: func(ctx context.Context) error {
			if sessions, lsErr := s.storage.ListItemSessions(ctx, req.Msg.ItemId); lsErr == nil {
				s.commitAndPushItemWorktrees(ctx, sessions)
			}
			return nil
		},
	})
	if err != nil {
		return nil, transitionConnectError(err, req.Msg.ItemId, "archive backlog item")
	}

	// Best-effort: clean up git worktrees for work sessions on archive.
	if sessions, lsErr := s.storage.ListItemSessions(ctx, req.Msg.ItemId); lsErr == nil {
		s.cleanupItemWorktrees(session.WithCleanupPath(ctx, session.CleanupPathArchiveRPC), sessions)
	}

	return connect.NewResponse(&sessionv1.ArchiveBacklogItemResponse{
		Item: backlogproto.BacklogItemToProto(archived, s.engine, s.buildCostLookup()),
	}), nil
}

// --- UnarchiveBacklogItem ---

// UnarchiveBacklogItem clears archived_at and restores the item to "idea".
// It does not attempt to recreate worktrees deleted at archive time.
// +api: backlog:unarchive-item
func (s *BacklogService) UnarchiveBacklogItem(
	ctx context.Context,
	req *connect.Request[sessionv1.UnarchiveBacklogItemRequest],
) (*connect.Response[sessionv1.UnarchiveBacklogItemResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	unarchived, err := s.storage.GatedUnarchive(ctx, backlogdto.TransitionRequest{
		Caller:      domain.CallerOperatorUnarchiveRPC,
		ItemID:      req.Msg.ItemId,
		TriggeredBy: instance.TriggeredByUser,
	})
	if err != nil {
		return nil, transitionConnectError(err, req.Msg.ItemId, "unarchive backlog item")
	}

	return connect.NewResponse(&sessionv1.UnarchiveBacklogItemResponse{
		Item: backlogproto.BacklogItemToProto(unarchived, s.engine, s.buildCostLookup()),
	}), nil
}

const maxWaiverReason = 2000

// --- WaiveAcceptanceCriterion ---

// WaiveAcceptanceCriterion records an audited waiver of one acceptance criterion. It is owner-only:
// it needs a signed-in browser, and a request carrying an agent-session identity is denied. Every
// attempt, applied or refused, is written to the AC audit trail.
// +api: WaiveAcceptanceCriterion
func (s *BacklogService) WaiveAcceptanceCriterion(
	ctx context.Context,
	req *connect.Request[sessionv1.WaiveAcceptanceCriterionRequest],
) (*connect.Response[sessionv1.WaiveAcceptanceCriterionResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	m := req.Msg
	ctx = domain.WithAcActor(ctx, acActorFromRequest(ctx, req.Header(), req.Peer().Addr))
	idx := int(m.CriterionIndex)

	current, err := s.storage.GetBacklogItem(ctx, m.ItemId)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || ent.IsNotFound(err) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", m.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to load item: %w", err))
	}
	deny := func(code connect.Code, outcome string, cause error) (*connect.Response[sessionv1.WaiveAcceptanceCriterionResponse], error) {
		s.recordDeniedAcAttempt(ctx, current.ID, idx, m.Reason, outcome)
		return nil, connect.NewError(code, cause)
	}
	ownerErr := middleware.RequireOwner(ctx)
	switch {
	case domain.AcActorFrom(ctx).Class == domain.AcActorAgentSession:
		return deny(connect.CodePermissionDenied, "denied:agent_session",
			errors.New("acceptance criteria cannot be waived from a request carrying an agent-session identity"))
	case ownerErr != nil:
		s.recordDeniedAcAttempt(ctx, current.ID, idx, m.Reason, "denied:not_signed_in")
		return nil, ownerErr
	case current.ArchivedAt != nil || current.Status == string(domain.BacklogStatusDone) || current.Status == string(domain.BacklogStatusArchived):
		return deny(connect.CodeFailedPrecondition, "denied:item_terminal",
			fmt.Errorf("backlog item %q is %s; its criteria can no longer be waived", m.ItemId, current.Status))
	case strings.TrimSpace(m.Reason) == "":
		return deny(connect.CodeInvalidArgument, "rejected:reason_required", backlogdto.ErrWaiverReasonRequired)
	case len(m.Reason) > maxWaiverReason:
		return deny(connect.CodeInvalidArgument, "rejected:reason_too_long", fmt.Errorf("waiver reason is limited to %d bytes", maxWaiverReason))
	}

	err = s.storage.WaiveAcCriterion(ctx, m.ItemId, idx, m.Reason)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", m.ItemId))
	case errors.Is(err, backlogdto.ErrAcCriterionAlreadyDone), errors.Is(err, backlogdto.ErrAcCriterionAlreadyWaived):
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, backlogdto.ErrWaiverReasonRequired), errors.Is(err, backlogdto.ErrAcCriterionOutOfRange):
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to waive criterion: %w", err))
	}
	item, err := s.storage.GetBacklogItem(ctx, m.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload item: %w", err))
	}
	return connect.NewResponse(&sessionv1.WaiveAcceptanceCriterionResponse{
		Item: backlogproto.BacklogItemToProto(item, s.engine, s.buildCostLookup()),
	}), nil
}

// --- DeleteBacklogItem ---

// DeleteBacklogItem permanently removes an item and all its child records.
// +api: backlog:delete-item
func (s *BacklogService) DeleteBacklogItem(
	ctx context.Context,
	req *connect.Request[sessionv1.DeleteBacklogItemRequest],
) (*connect.Response[sessionv1.DeleteBacklogItemResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	if err := s.checkEpicDeletable(ctx, req.Msg.ItemId); err != nil {
		return nil, err
	}
	if err := s.storage.DeleteBacklogItem(ctx, req.Msg.ItemId); err != nil {
		if ent.IsNotFound(err) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to delete backlog item: %w", err))
	}

	return connect.NewResponse(&sessionv1.DeleteBacklogItemResponse{}), nil
}

// --- AddBacklogItemDependency ---

// AddBacklogItemDependency marks BlockedItemId as depending on (blocked by)
// BlockerItemId, so DequeueNextQueuedItems skips it until the blocker
// resolves (reaches done or archived status, or is deleted).
// +api: backlog:add-item-dependency
func (s *BacklogService) AddBacklogItemDependency(
	ctx context.Context,
	req *connect.Request[sessionv1.AddBacklogItemDependencyRequest],
) (*connect.Response[sessionv1.AddBacklogItemDependencyResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	edge := backlogdto.BacklogItemDependencyEdge{
		BlockerID: req.Msg.BlockerItemId,
		BlockedID: req.Msg.BlockedItemId,
	}
	if err := s.storage.AddBacklogItemDependency(ctx, edge); err != nil {
		if errors.Is(err, backlogdto.ErrDependencyCycle) {
			s.escalateEpicDependencyCycle(ctx, edge)
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("dependency would create a cycle: %w", err))
		}
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item not found: %w", err))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to add backlog item dependency: %w", err))
	}

	updated, err := s.storage.GetBacklogItem(ctx, req.Msg.BlockedItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item after adding dependency: %w", err))
	}

	pb := backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup())
	s.attachDependencies(ctx, pb)
	return connect.NewResponse(&sessionv1.AddBacklogItemDependencyResponse{Item: pb}), nil
}

// RemoveBacklogItemDependency deletes the blocker->blocked edge. Idempotent:
// removing an edge that does not exist succeeds and returns the blocked item.
// +api: backlog:remove-item-dependency
func (s *BacklogService) RemoveBacklogItemDependency(
	ctx context.Context,
	req *connect.Request[sessionv1.RemoveBacklogItemDependencyRequest],
) (*connect.Response[sessionv1.RemoveBacklogItemDependencyResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if req.Msg.BlockerItemId == "" || req.Msg.BlockedItemId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("blocker_item_id and blocked_item_id are required"))
	}
	edge := backlogdto.BacklogItemDependencyEdge{
		BlockerID: req.Msg.BlockerItemId,
		BlockedID: req.Msg.BlockedItemId,
	}
	if err := s.storage.RemoveBacklogItemDependency(ctx, edge); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item not found: %w", err))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to remove backlog item dependency: %w", err))
	}
	updated, err := s.storage.GetBacklogItem(ctx, req.Msg.BlockedItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item after removing dependency: %w", err))
	}
	pb := backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup())
	s.attachDependencies(ctx, pb)
	return connect.NewResponse(&sessionv1.RemoveBacklogItemDependencyResponse{Item: pb}), nil
}

// ListBacklogItemDependencies returns both directions of an item's dependency edges.
// +api: backlog:list-item-dependencies
func (s *BacklogService) ListBacklogItemDependencies(
	ctx context.Context,
	req *connect.Request[sessionv1.ListBacklogItemDependenciesRequest],
) (*connect.Response[sessionv1.ListBacklogItemDependenciesResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if req.Msg.ItemId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("item_id is required"))
	}
	blockedBy, blocking, err := s.storage.ListBacklogItemDependencies(ctx, req.Msg.ItemId)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item not found: %w", err))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list backlog item dependencies: %w", err))
	}
	return connect.NewResponse(&sessionv1.ListBacklogItemDependenciesResponse{
		BlockedBy: backlogproto.DependencyRefsToProto(blockedBy),
		Blocking:  backlogproto.DependencyRefsToProto(blocking),
	}), nil
}

// attachDependencies fills pb.BlockedBy/Blocking. Best-effort: a failed lookup
// is logged and leaves the fields empty rather than failing the whole read.
// Deliberately not called from ListBacklogItems (N+1).
func (s *BacklogService) attachDependencies(ctx context.Context, pb *sessionv1.BacklogItem) {
	blockedBy, blocking, err := s.storage.ListBacklogItemDependencies(ctx, pb.Id)
	if err != nil {
		log.ErrorLog().Printf("[attachDependencies] failed to load dependencies for %s: %v", pb.Id, err)
		return
	}
	pb.BlockedBy = backlogproto.DependencyRefsToProto(blockedBy)
	pb.Blocking = backlogproto.DependencyRefsToProto(blocking)
}

// --- TransitionBacklogItemStatus ---

// resolveLatestWorkCommit returns the true current tip commit of the work
// session identified by sessionUUID — never ItemSessionSummary.LastCommitSha,
// which is only ever seeded once at session spawn with the pre-work base SHA
// (see the UpdateItemSessionGitActivity calls in backlog_service_triage.go/
// backlog_service_sync.go, all of which pass baseSHA) and is never updated
// afterward as the agent commits real work. Treating that field as "the
// agent's latest commit" made isCodeShippedToMain trivially true for nearly
// any item, because a branch's own base commit is — by construction — always
// an ancestor of main. Confirmed live 2026-07-21: archived items 693c2700,
// 61684863, and 40cf8885 were all approved as "shipped" by this gate despite
// each having real, unmerged work and no PR ever opened. Mirrors
// session.BacklogLifecycleListener's identical fix for
// reconcileBouncingItems' equivalent no-PR fallback
// (session/backlog_lifecycle.go).
//
// Prefers the session's own worktree HEAD; falls back to resolving the
// branch's tip directly in repoPath if the worktree directory is gone, since
// worktrees of the same repo share one object store. Returns "" if neither
// resolves.
func (s *BacklogService) resolveLatestWorkCommit(ctx context.Context, sessionUUID, repoPath string) string {
	wt, err := s.storage.GetWorktreeDataBySessionUUID(ctx, sessionUUID)
	if err != nil {
		log.WarningLog().Printf("resolveLatestWorkCommit: no worktree data for session %s: %v", sessionUUID, err)
		return ""
	}
	if wt.WorktreePath != "" {
		if info, statErr := os.Stat(wt.WorktreePath); statErr == nil && info.IsDir() {
			if sha, headErr := pipeline.GetGitHeadSHA(wt.WorktreePath); headErr == nil && sha != "" {
				return sha
			}
		}
	}
	if wt.BranchName == "" {
		return ""
	}
	sha, revErr := backlog.ResolveBranchTip(ctx, repoPath, wt.BranchName)
	if revErr != nil {
		log.WarningLog().Printf("resolveLatestWorkCommit: rev-parse %s in %s: %v", wt.BranchName, repoPath, revErr)
		return ""
	}
	return sha
}

// isCodeShippedToMain reports whether itemID's most recent work session's
// current tip commit (resolveLatestWorkCommit, NOT the session's stale
// LastCommitSha field — see that function's doc comment) has actually landed
// on main — locally or via a merged PR pushed to origin. Returns true when
// there is nothing to verify (no work session ever ran, or no commit could be
// resolved for it) or the commit is confirmed on main; false when there IS a
// commit that could not be confirmed shipped, or the check itself failed
// (fails closed — callers must not silently mark an item done just because
// verification was unavailable).
//
// This is the single check shared by every path that can transition an item to
// done — the RPC handler, TriggerReReview's and SubmitManualReview's auto-transition
// on a PASS verdict — so "approved" (a review verdict) and "shipped" (code actually on
// main) stay two independently-enforced gates everywhere, not just at the one call
// site a human happens to go through.
func (s *BacklogService) isCodeShippedToMain(ctx context.Context, itemID, repoPath, logPrefix string) bool {
	itemSessions, err := s.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[%s] isCodeShippedToMain: failed to load item sessions for item %s: %v", logPrefix, itemID, err)
		return false
	}
	var lastWorkSessionUUID string
	for _, is := range itemSessions {
		// Ascending by CreatedAt (ListItemSessions' query order) — keep overwriting
		// so this ends up holding the *most recent* work session.
		if is.Role == instance.SessionRoleWork {
			lastWorkSessionUUID = is.SessionUUID
		}
	}
	if lastWorkSessionUUID == "" {
		return true // no work session ever ran — nothing to verify
	}
	lastCommitSha := s.resolveLatestWorkCommit(ctx, lastWorkSessionUUID, repoPath)
	if lastCommitSha == "" {
		return true // nothing resolvable — nothing to verify
	}
	onMain, mainErr := git.IsCommitOnMain(repoPath, backlogkernel.PrFixMainBranch, lastCommitSha)
	if mainErr != nil {
		log.WarningLog().Printf("[%s] isCodeShippedToMain: failed to verify commit %s on main for item %s: %v", logPrefix, lastCommitSha, itemID, mainErr)
		return false
	}
	return onMain
}

// isLiveBacklogStatusForSendBack is deliberately a superset of
// superseded_session_sweeper.go's InProgress||Review sweep scope: a PRPending
// or Done item can still carry a stale, never-torn-down session row (the
// terminal-transition archive sweep kills the tmux pane but never calls
// UpdateItemSessionEnded) that this send-back path must stop too.
func isLiveBacklogStatusForSendBack(from domain.BacklogStatus) bool {
	return from == domain.BacklogStatusInProgress || from == domain.BacklogStatusReview ||
		from == domain.BacklogStatusPRPending || from == domain.BacklogStatusDone
}

// isFailedPreconditionGuardError reports whether guardErr is one of
// TransitionGuard's sentinel errors (session/domain/backlog.go) that
// represent a business-rule precondition not yet met, as opposed to a
// structurally invalid request — the distinction TransitionBacklogItemStatus
// uses to choose CodeFailedPrecondition over CodeInvalidArgument.
func isFailedPreconditionGuardError(guardErr error) bool {
	for _, sentinel := range []error{
		domain.ErrACRequired,
		domain.ErrPlanRequired,
		domain.ErrPlanArtifactsRequired,
		domain.ErrPlanArtifactsMissing,
		domain.ErrVerdictRequired,
		domain.ErrCodeNotOnMain,
		domain.ErrVerdictClearRequiredForReady,
		domain.ErrUnresolvedBlockers,
	} {
		if errors.Is(guardErr, sentinel) {
			return true
		}
	}
	return false
}

// isTransitionDenial reports whether err is the engine refusing a transition
// (graph, Configured gate or Default guard) rather than a write failure.
func isTransitionDenial(err error) bool {
	return errors.Is(err, domain.ErrTransitionNotAllowed) ||
		errors.Is(err, domain.ErrGateNotSatisfied) ||
		isFailedPreconditionGuardError(err)
}

// transitionConnectError maps a Gated* entry point's error to its RPC code:
// NotFound for a missing item, Aborted for a lost compare-and-swap,
// FailedPrecondition for a Default guard sentinel, InvalidArgument for a graph
// or Configured-gate denial. what completes "failed to ...: %w" for the rest.
// kibitzer:ignore primitive-obsession -- itemID and what are an id and a message fragment, not interchangeable values
func transitionConnectError(err error, itemID, what string) error {
	switch {
	case ent.IsNotFound(err) || errors.Is(err, domain.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", itemID))
	case errors.Is(err, domain.ErrPreconditionFailed):
		return connect.NewError(connect.CodeAborted, err)
	case isFailedPreconditionGuardError(err), errors.Is(err, backlogdto.ErrIntegrationCheckPending):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case isTransitionDenial(err):
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to %s: %w", what, err))
}

// TransitionBacklogItemStatus moves an item through the status state machine.
// +api: backlog:transition-status
func (s *BacklogService) TransitionBacklogItemStatus(
	ctx context.Context,
	req *connect.Request[sessionv1.TransitionBacklogItemStatusRequest],
) (*connect.Response[sessionv1.TransitionBacklogItemStatusResponse], error) {
	triggeredBy := domain.TransitionActorFromContext(ctx)
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	// Load current item to check CanTransitionBacklog.
	item, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if ent.IsNotFound(err) || errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	}

	from := domain.BacklogStatus(item.Status)
	to := domain.BacklogStatus(req.Msg.TargetStatus)
	if triggeredBy == instance.TriggeredByAgent {
		unlock, err := s.checkAgentEpicMove(ctx, item, to)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		defer unlock()
	}
	// Gather the guard inputs (review verdict, unshipped code, unresolved
	// blockers) so TransitionGuard can evaluate its business rules. A PrURL alone
	// is not proof the code shipped, so BuildGuardInput verifies the most recent
	// work session's commit is an ancestor of main when moving to done.
	guardInput, blockersErr := s.BuildGuardInput(ctx, item, to, "TransitionBacklogItemStatus")
	if blockersErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check unresolved blockers: %w", blockersErr))
	}

	var precondition *backlogdto.BacklogItemPrecondition
	if req.Msg.ExpectedStatus != "" || req.Msg.ExpectedUpdatedAt != nil {
		precondition = &backlogdto.BacklogItemPrecondition{
			ExpectedStatus: req.Msg.ExpectedStatus,
		}
		if req.Msg.ExpectedUpdatedAt != nil {
			t := req.Msg.ExpectedUpdatedAt.AsTime()
			precondition.ExpectedUpdatedAt = &t
		}
	}

	// The gate decides the graph edge, the Default guards and any Configured
	// operator gate, then writes. For done, work branches are pushed after the
	// decision and before the write so changes are durable before the status
	// changes and the worktree is removed.
	gateReq := backlogdto.TransitionRequest{
		Caller:         domain.ResolveTransitionCaller(ctx),
		ItemID:         req.Msg.ItemId,
		Observed:       item,
		To:             to,
		Precondition:   precondition,
		TriggeredBy:    triggeredBy,
		OverrideReason: req.Msg.OverrideReason,
		Guard:          &guardInput,
	}
	if to == domain.BacklogStatusDone {
		gateReq.BeforeCommit = func(ctx context.Context) error {
			if sessions, lsErr := s.storage.ListItemSessions(ctx, req.Msg.ItemId); lsErr == nil {
				s.commitAndPushItemWorktrees(ctx, sessions)
			}
			return nil
		}
	}
	updated, err := s.storage.GatedTransition(ctx, gateReq)
	if err != nil {
		return nil, transitionConnectError(err, req.Msg.ItemId, "transition backlog item")
	}
	resolveStuckOnManualTransition(ctx, s.storage, req.Msg.ItemId, to)
	if domain.TransitionActorFromContext(ctx) == instance.TriggeredByUser { // an operator move obsoletes any spawn backoff; agent moves don't
		s.clearDequeueSpawnFailure(ctx, req.Msg.ItemId)
		s.storage.RecordManualNudgeForItem(ctx, req.Msg.ItemId, markerstore.ManualNudgeStatusTransition)
	}

	// override_reason set means this was a manual operator override (bypassing
	// TransitionGuard, per session.TransitionGuard's override handling above),
	// not a routine automated transition — make it visible, not a silent write.
	if req.Msg.OverrideReason != "" {
		note := fmt.Sprintf("Manually overridden by operator: %s -> %s (%s)", from, to, req.Msg.OverrideReason)
		if noteErr := s.storage.AppendProgressNote(ctx, req.Msg.ItemId, -1, note, string(to)); noteErr != nil {
			log.WarningLog().Printf("[TransitionBacklogItemStatus] failed to append override progress note for item %s: %v", req.Msg.ItemId, noteErr)
		}
		s.notifyManualOverride(updated.ID, updated.Title, fmt.Sprintf("status manually overridden %s -> %s: %s", from, to, req.Msg.OverrideReason))
	}

	// Best-effort: clean up git worktrees and archive work sessions on terminal
	// transitions, so they stop accumulating in the default session list once
	// their item is done/archived (see docs/tasks/workflow-history-and-archiving.md
	// — this reuses that epic's ArchivedAt mechanism, extended to backlog work
	// sessions which it originally excluded).
	if terminalstate.IsTerminalStatus(to) {
		s.CleanupTerminalItem(session.WithCleanupPath(ctx, session.CleanupPathTransition), req.Msg.ItemId)
	}

	// Backward to idea/refining: reset planning approval so triage must re-run.
	// Best-effort — a warning is logged but the transition itself is already committed.
	if to == domain.BacklogStatusIdea || to == domain.BacklogStatusRefining {
		planApproved := false
		planArtifactsPath := ""
		rejectionReason := ""
		if upd, resetErr := s.storage.UpdateBacklogItem(ctx, req.Msg.ItemId, backlogdto.BacklogItemUpdate{
			PlanApproved:        &planApproved,
			PlanArtifactsPath:   &planArtifactsPath,
			PlanRejectionReason: &rejectionReason,
			ClearPlanRejectedAt: true,
		}, nil); resetErr != nil {
			log.WarningLog().Printf("[TransitionBacklogItemStatus] failed to reset planning state for item %s: %v", req.Msg.ItemId, resetErr)
		} else {
			updated = upd
		}
	}

	// Backward from a live status to ready: stop any live work/review session so
	// it doesn't keep running against a now-superseded plan (mirrors
	// forceResetItem's teardown for "Restart Session" — see pitfalls.md §1: the
	// 2026-07-29 OOM leak shape this closes, and hasActiveWorkSession's later
	// spawn-block this prevents).
	if to == domain.BacklogStatusReady && isLiveBacklogStatusForSendBack(from) {
		s.stopLiveWorkAndReviewSessions(ctx, req.Msg.ItemId)
	}

	return connect.NewResponse(&sessionv1.TransitionBacklogItemStatusResponse{
		Item: backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup()),
	}), nil
}

// checkPlanArtifactsOnDisk returns an actionable, FailedPrecondition-shaped
// error for ApprovePlan/RejectPlan when item has no usable plan artifacts,
// or nil when it does. It distinguishes the two ways that can happen —
// "triage never wrote plan_artifacts_path" (empty field: the item needs
// TriggerTriage) vs. "it was written but the directory is gone now" (stale
// field: a worktree got cleaned up after triage succeeded, or deleted
// out-of-band; re-running triage, not retrying the same action, is the fix) —
// rather than the single "re-run TriggerTriage" message both cases used to
// share, which was actively misleading for the second case (see backlog item
// 1cfae441-8953-41e6-803d-959062119d4f).
func checkPlanArtifactsOnDisk(item *backlogdto.BacklogItemData) error {
	if item.PlanArtifactsPath == "" {
		return fmt.Errorf("no plan artifacts found — run TriggerTriage first")
	}
	if _, statErr := os.Stat(item.PlanArtifactsPath); statErr != nil {
		return fmt.Errorf("plan artifacts path %q is recorded but no longer exists on disk (triage ran, but its worktree or output was since removed) — re-run triage to regenerate it: %w", item.PlanArtifactsPath, statErr)
	}
	return nil
}

// --- ApprovePlan ---

// ApprovePlan marks the planning artifacts for an item as approved.
// +api: backlog:approve-plan
func (s *BacklogService) ApprovePlan(
	ctx context.Context,
	req *connect.Request[sessionv1.ApprovePlanRequest],
) (*connect.Response[sessionv1.ApprovePlanResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if err := middleware.RequireOwner(ctx); err != nil {
		return nil, err
	}

	item, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	}

	if planErr := checkPlanArtifactsOnDisk(item); planErr != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, planErr)
	}
	if err := s.checkEpicApproval(ctx, req, item); err != nil {
		return nil, err
	}

	now := time.Now()
	approved := true
	clearedReason := ""
	update := backlogdto.BacklogItemUpdate{
		PlanApproved:        &approved,
		PlanApprovedAt:      &now,
		PlanRejectionReason: &clearedReason,
		ClearPlanRejectedAt: true,
	}

	updated, err := s.storage.UpdateBacklogItem(ctx, req.Msg.ItemId, update, nil)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to approve plan: %w", err))
	}
	if updated.ItemType == epicplan.ItemTypeEpic {
		s.dispatchEpicsSoon()
	}

	return connect.NewResponse(&sessionv1.ApprovePlanResponse{
		Item: backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup()),
	}), nil
}

// --- RejectPlan ---

// maxRejectReasonLength caps the free-text rejection reason. No RPC in this
// server currently enforces a request-size cap (see grep for WithReadMaxBytes
// across server/ — a known, pre-existing, repo-wide gap), but this is a new
// mutating write path, so it gets an explicit cap rather than waiting on that
// broader fix. Matches session.MaxNoteLength/MaxSteerMessageLength's value; a
// local constant is used here since reject-reason isn't the same domain
// concept as either of those and doesn't warrant coupling to them.
const maxRejectReasonLength = 10000

// RejectPlan records a rejection reason for the item's current plan
// artifacts and clears any existing approval. Does not itself trigger
// regeneration — see project_plans/plan-approval-ux/decisions/ADR-002.
// +api: backlog:reject-plan
func (s *BacklogService) RejectPlan(
	ctx context.Context,
	req *connect.Request[sessionv1.RejectPlanRequest],
) (*connect.Response[sessionv1.RejectPlanResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if err := middleware.RequireOwner(ctx); err != nil {
		return nil, err
	}

	reason := strings.TrimSpace(req.Msg.Reason)
	if reason == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("reason is required"))
	}
	if len(reason) > maxRejectReasonLength {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("reason exceeds maximum length of %d bytes", maxRejectReasonLength))
	}

	item, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	}

	if planErr := checkPlanArtifactsOnDisk(item); planErr != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, planErr)
	}

	now := time.Now()
	approvalReset := false
	update := backlogdto.BacklogItemUpdate{
		PlanRejectionReason: &reason,
		PlanRejectedAt:      &now,
		PlanApproved:        &approvalReset,
	}

	updated, err := s.storage.UpdateBacklogItem(ctx, req.Msg.ItemId, update, nil)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reject plan: %w", err))
	}

	return connect.NewResponse(&sessionv1.RejectPlanResponse{
		Item: backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup()),
	}), nil
}

// --- ItemSource handlers ---

// CreateItemSource registers a new external plugin source.
// +api: backlog:create-source
func (s *BacklogService) CreateItemSource(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateItemSourceRequest],
) (*connect.Response[sessionv1.CreateItemSourceResponse], error) {
	if s.sourceBackend == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	data := backlogdto.ItemSourceData{
		PluginID:    req.Msg.PluginId,
		DisplayName: req.Msg.DisplayName,
		Enabled:     true,
		Config:      req.Msg.ConfigJson,
	}
	if req.Msg.Token != "" {
		data.TokenConfigured = true
		merged, mergeErr := encryptAndMergeToken(s.cfg, req.Msg.Token, data.Config)
		if mergeErr != nil {
			return nil, connect.NewError(connect.CodeInternal, mergeErr)
		}
		data.Config = merged
	}

	created, err := s.sourceBackend.CreateItemSource(ctx, data)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create item source: %w", err))
	}

	return connect.NewResponse(&sessionv1.CreateItemSourceResponse{
		Source: backlogproto.ItemSourceToProto(created),
	}), nil
}

// UpdateItemSource modifies configuration for an existing item source.
// +api: backlog:update-source
func (s *BacklogService) UpdateItemSource(
	ctx context.Context,
	req *connect.Request[sessionv1.UpdateItemSourceRequest],
) (*connect.Response[sessionv1.UpdateItemSourceResponse], error) {
	if s.sourceBackend == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	update := backlogdto.ItemSourceUpdate{}
	if req.Msg.DisplayName != "" {
		dn := req.Msg.DisplayName
		update.DisplayName = &dn
	}
	enabled := req.Msg.Enabled
	update.Enabled = &enabled
	fwd := req.Msg.ForwardSyncEnabled
	update.ForwardSyncEnabled = &fwd
	bwd := req.Msg.BackwardSyncEnabled
	update.BackwardSyncEnabled = &bwd
	label := req.Msg.ForwardSyncCloseLabel
	update.ForwardSyncCloseLabel = &label
	if req.Msg.Token != "" {
		// UpdateItemSource replaces the config wholesale (no prior config to merge).
		tokenJSON, mergeErr := encryptAndMergeToken(s.cfg, req.Msg.Token, "")
		if mergeErr != nil {
			return nil, connect.NewError(connect.CodeInternal, mergeErr)
		}
		update.Config = &tokenJSON
	}

	updated, err := s.sourceBackend.UpdateItemSource(ctx, req.Msg.SourceId, update)
	if err != nil {
		// EntRepository.UpdateItemSource re-wraps ent's *ent.NotFoundError as
		// domain.ErrNotFound before returning (session/backlogstore/status_writers.go),
		// so the check here must match against that sentinel — ent.IsNotFound
		// would never match since the original *ent.NotFoundError is not preserved
		// in the wrap chain.
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("item source %q not found", req.Msg.SourceId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update item source: %w", err))
	}

	return connect.NewResponse(&sessionv1.UpdateItemSourceResponse{
		Source: backlogproto.ItemSourceToProto(updated),
	}), nil
}

// DeleteItemSource removes an external item source registration.
// +api: backlog:delete-source
func (s *BacklogService) DeleteItemSource(
	ctx context.Context,
	req *connect.Request[sessionv1.DeleteItemSourceRequest],
) (*connect.Response[sessionv1.DeleteItemSourceResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	if err := s.storage.DeleteItemSource(ctx, req.Msg.SourceId); err != nil {
		if ent.IsNotFound(err) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("item source %q not found", req.Msg.SourceId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to delete item source: %w", err))
	}

	return connect.NewResponse(&sessionv1.DeleteItemSourceResponse{}), nil
}

// --- Session-linked handlers ---

// SpawnSessionFromItem creates a new AI agent session for a backlog item.
// +api: backlog:spawn-session

// OverrideVerdict manually overrides a review verdict for an item session.
// +api: backlog:override-verdict
func (s *BacklogService) OverrideVerdict(
	ctx context.Context,
	req *connect.Request[sessionv1.OverrideVerdictRequest],
) (*connect.Response[sessionv1.OverrideVerdictResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	// 1. Validate override reason.
	if req.Msg.OverrideReason == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("override_reason is required"))
	}

	// 2. Load the ItemSession by entity UUID to get the linked BacklogItem ID.
	is, err := s.storage.GetItemSession(ctx, req.Msg.ItemSessionId)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound,
				fmt.Errorf("item session %q not found", req.Msg.ItemSessionId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get item session: %w", err))
	}

	// Get the linked BacklogItem ID from the ItemSessionSummary.
	itemID := is.BacklogItemID
	if itemID == "" {
		return nil, connect.NewError(connect.CodeInternal,
			fmt.Errorf("item session %q has no linked backlog item", req.Msg.ItemSessionId))
	}

	// 3. Determine outcome based on to_status.
	outcome := domain.ReviewVerdictPass
	if req.Msg.ToStatus == string(domain.BacklogStatusInProgress) {
		outcome = domain.ReviewVerdictFail
	}

	// 4. Save/upsert the ReviewVerdict with override fields.
	now := time.Now()
	if verdictErr := s.storage.SaveReviewVerdict(ctx, is.ID, backlogdto.ReviewVerdictData{
		OverallOutcome:    outcome,
		Summary:           fmt.Sprintf("Manual override: %s", req.Msg.OverrideReason),
		DiffHash:          s.storage.ComputeCurrentDiffHash(ctx, itemID),
		ReviewedCommitSha: s.storage.ComputeReviewedCommitSha(ctx, itemID),
		OverrideBy:        "user",
		OverrideReason:    req.Msg.OverrideReason,
		OverrideAt:        &now,
	}); verdictErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to save review verdict: %w", verdictErr))
	}

	// 5. Transition item to target status if valid (validate via state machine).
	var updatedItem *backlogdto.BacklogItemData
	if req.Msg.ToStatus != "" {
		toStatus := domain.BacklogStatus(req.Msg.ToStatus)
		currentItem, currentErr := s.storage.GetBacklogItem(ctx, itemID)
		if currentErr != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to load item for transition: %w", currentErr))
		}
		// CAS-protected like every other transition write path (see
		// TransitionBacklogItemStatus above) — a nil precondition here would
		// let this unconditional write silently clobber a transition that
		// happened concurrently between the GetBacklogItem read above and
		// this write.
		updatedAt := currentItem.UpdatedAt
		updated, transErr := s.storage.GatedTransition(ctx, backlogdto.TransitionRequest{ //nolint:silenttransition a denial is returned below; any other write failure is shown by the fallback reload, which returns the item's true post-transition state in the RPC response
			Caller:   domain.CallerOperatorOverrideVerdict,
			ItemID:   itemID,
			Observed: currentItem,
			To:       toStatus,
			Precondition: &backlogdto.BacklogItemPrecondition{
				ExpectedStatus:    currentItem.Status,
				ExpectedUpdatedAt: &updatedAt,
			},
			TriggeredBy: instance.TriggeredByUser,
			// The operator's required reason frees the verdict guards, as the
			// verdict they just overrode would have blocked them.
			OverrideReason: req.Msg.OverrideReason,
		})
		switch {
		case transErr == nil:
			updatedItem = updated
		case isTransitionDenial(transErr):
			code := connect.CodeOf(transitionConnectError(transErr, itemID, ""))
			return nil, connect.NewError(code, fmt.Errorf("override verdict recorded, but the item was not moved to %s: %w", toStatus, transErr))
		default:
			log.ErrorLog().Printf("[OverrideVerdict] failed to transition item %s to %s: %v", itemID, toStatus, transErr)
		}
	}

	// Fall back to loading item if transition was skipped or failed.
	if updatedItem == nil {
		updatedItem, err = s.storage.GetBacklogItem(ctx, itemID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item: %w", err))
		}
	}

	return connect.NewResponse(&sessionv1.OverrideVerdictResponse{
		Item: backlogproto.BacklogItemToProto(updatedItem, s.engine, s.buildCostLookup()),
	}), nil
}

// SubmitManualReview allows a user to submit a review verdict directly,
// without running an AI review session.
// +api: backlog:submit-manual-review
func (s *BacklogService) SubmitManualReview(
	ctx context.Context,
	req *connect.Request[sessionv1.SubmitManualReviewRequest],
) (*connect.Response[sessionv1.SubmitManualReviewResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}
	if req.Msg.ItemId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("item_id is required"))
	}
	if req.Msg.Summary == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("summary is required"))
	}

	overall := domain.ReviewOutcome(req.Msg.OverallOutcome)
	if !overall.IsValid() {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("overall_outcome must be PASS, FAIL, PARTIAL, or UNVERIFIABLE; got %q", req.Msg.OverallOutcome))
	}

	// Load item to get AC criteria.
	item, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	}

	// Build per-criterion verdicts: use provided ones or synthesize from overall.
	var cvs []domain.CriterionVerdict
	if len(req.Msg.PerCriterionVerdicts) > 0 {
		for _, pv := range req.Msg.PerCriterionVerdicts {
			cvs = append(cvs, domain.CriterionVerdict{
				CriterionIndex: int(pv.CriterionIndex),
				Outcome:        domain.ReviewOutcome(pv.Outcome),
				Evidence:       pv.Evidence,
				FailureClass:   domain.FailureClass(pv.FailureClass),
				ProposedWaiver: pv.ProposedWaiver,
			})
		}
	} else {
		// Synthesize one verdict per AC using the overall outcome.
		criteria, _ := domain.ParseAcCriteria(item.AcceptanceCriteria)
		for _, ac := range criteria {
			cvs = append(cvs, domain.CriterionVerdict{
				CriterionIndex: ac.Index,
				Outcome:        overall,
				Evidence:       fmt.Sprintf("Manual review: %s", req.Msg.Summary),
			})
		}
	}

	perCriterionJSON, _ := json.Marshal(cvs)
	now := time.Now()

	// Create a synthetic review ItemSession + verdict atomically.
	syntheticUUID := "manual-review-" + req.Msg.ItemId[:8] + "-" + fmt.Sprintf("%d", now.UnixNano())
	is, createErr := s.storage.CreateItemSessionWithVerdict(ctx, backlogdto.ItemSessionData{
		ItemID:      req.Msg.ItemId,
		SessionUUID: syntheticUUID,
		SessionRole: instance.SessionRoleReview,
		AcSnapshot:  item.AcceptanceCriteria,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome:    overall,
		PerCriterion:      string(perCriterionJSON),
		Summary:           req.Msg.Summary,
		DiffHash:          s.storage.ComputeCurrentDiffHash(ctx, req.Msg.ItemId),
		ReviewedCommitSha: s.storage.ComputeReviewedCommitSha(ctx, req.Msg.ItemId),
		OverrideBy:        "user",
		OverrideReason:    "manual review",
		OverrideAt:        &now,
	})
	if createErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to save manual review verdict: %w", createErr))
	}
	if endErr := s.storage.UpdateItemSessionEndedWithReason(ctx, is.ID, now, domain.EndReasonClean); endErr != nil { //nolint:silenttransition bookkeeping timestamp only; the PASS/done transition below (which does notify on failure) is what actually gates forward progress here
		log.WarningLog().Printf("[SubmitManualReview] UpdateItemSessionEnded: %v", endErr)
	}

	// If PASS, transition item to done (only from review status) — but only once
	// the most recent work commit is verified on main. A PASS verdict says the
	// code is good, not that it has shipped; a manual review here must not
	// silently mark an item done for code that's still sitting in an open PR.
	// The item's "Ship PR" action (steer/ship.go) is the intended
	// recovery path once left here (docs/tasks/backlog-feature-improvement.md,
	// 2026-07-18 update).
	if overall == domain.ReviewVerdictPass {
		if item.Status == string(domain.BacklogStatusReview) {
			if !s.isCodeShippedToMain(ctx, req.Msg.ItemId, item.RepoPath, "SubmitManualReview") {
				log.InfoLog().Printf("[SubmitManualReview] item=%s PASS verdict but code not verified on main — leaving in review for manual transition/override", req.Msg.ItemId)
			} else {
				// Observed is left unset so the gate re-reads the item: the
				// verdict was just saved, and the guard input below already says
				// PASS on main. That keeps the write's CAS on status alone.
				guard := backlogdto.NewBacklogItemTransitionInput(item, domain.BacklogStatusReview)
				guard.OverallOutcome = overall
				if _, transErr := s.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
					Caller:       domain.CallerOperatorManualReview,
					ItemID:       req.Msg.ItemId,
					To:           domain.BacklogStatusDone,
					Precondition: &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusReview)},
					TriggeredBy:  instance.TriggeredByUser,
					Guard:        &guard,
				}); transErr != nil {
					if isTransitionDenial(transErr) {
						code := connect.CodeOf(transitionConnectError(transErr, req.Msg.ItemId, ""))
						return nil, connect.NewError(code, fmt.Errorf("manual review verdict recorded, but the item was not moved to done: %w", transErr))
					}
					log.WarningLog().Printf("[SubmitManualReview] PASS but transition to done failed: %v", transErr)
					// Same shape as TriggerReReview's PASS->done path: code is
					// confirmed shipped to main but the item is left stuck in review.
					s.notifyTransitionFailed(req.Msg.ItemId, item.Title, "a manual PASS verdict was submitted and code was confirmed shipped to main, but the item's transition to done failed", transErr)
				}
			}
		}
	}

	// Reload item to return updated state.
	updated, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item: %w", err))
	}

	return connect.NewResponse(&sessionv1.SubmitManualReviewResponse{
		Item: backlogproto.BacklogItemToProto(updated, s.engine, s.buildCostLookup()),
	}), nil
}

package backlogsvc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/pipelinemode"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

// ─── pipeline_mode presence gating (Story 1.4.4) ───────────────────────────────

// TestUpdateBacklogItem_should_PreserveExistingPipelineMode_When_FieldOmittedFromRequest
// is the regression test for the proto3-bool-clobbering bug class this field was
// specifically designed to avoid: an UpdateBacklogItem request that omits
// pipeline_mode entirely (req.Msg.PipelineMode == nil) must never clobber the
// item's existing stored mode back to "".
func TestUpdateBacklogItem_should_PreserveExistingPipelineMode_When_FieldOmittedFromRequest(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	quick := "quick"
	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item using quick mode",
		PipelineMode: &quick,
	}))
	require.NoError(t, err)
	require.NotNil(t, created.Msg.Item.PipelineMode)
	require.Equal(t, "quick", *created.Msg.Item.PipelineMode)

	// pipeline_mode is deliberately left unset (nil) on this request.
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId: created.Msg.Item.Id,
		Title:  "renamed item",
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.PipelineMode)
	assert.Equal(t, "quick", *updated.Msg.Item.PipelineMode, "omitted pipeline_mode must not clobber the item's existing mode")
}

// TestUpdateBacklogItem_should_ResetPipelineModeToEmptyString_When_FieldExplicitlySetToEmptyString
// proves the other half of presence-gating: an explicitly-present empty string
// (req.Msg.PipelineMode != nil && *req.Msg.PipelineMode == "") is a real reset
// request, distinct from "omitted", and must be honored.
func TestUpdateBacklogItem_should_ResetPipelineModeToEmptyString_When_FieldExplicitlySetToEmptyString(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	quick := "quick"
	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item using quick mode",
		PipelineMode: &quick,
	}))
	require.NoError(t, err)

	empty := ""
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:       created.Msg.Item.Id,
		PipelineMode: &empty,
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.PipelineMode)
	assert.Equal(t, "", *updated.Msg.Item.PipelineMode, "explicit empty pipeline_mode must reset the item's mode")
}

// TestCreateBacklogItem_should_SetPipelineModeFromRequest_When_FieldPresent verifies
// CreateBacklogItem persists a non-default pipeline_mode supplied on the request
// (Story 1.4.4).
func TestCreateBacklogItem_should_SetPipelineModeFromRequest_When_FieldPresent(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	quick := "quick"
	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item using quick mode",
		PipelineMode: &quick,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.PipelineMode)
	assert.Equal(t, "quick", *resp.Msg.Item.PipelineMode)
}

// ─── backlog:sdd-default-pipeline flag (project_plans/backlog-sdd-default-pipeline) ──

// TestCreateBacklogItem_should_DefaultPipelineModeToSDD_When_FlagEnabledAndFieldOmitted
// is the positive case for the opt-in default: with the flag on and no explicit
// pipeline_mode on the request, a brand-new item defaults to "sdd" instead of "".
func TestCreateBacklogItem_should_DefaultPipelineModeToSDD_When_FlagEnabledAndFieldOmitted(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.SddDefaultPipelineFlagName, true))
	svc := newBacklogService(t)

	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item with no explicit pipeline mode",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.PipelineMode)
	assert.Equal(t, pipelinemode.DefaultSDDPipelineModeSlug, *resp.Msg.Item.PipelineMode)
}

// TestCreateBacklogItem_should_NotDefaultPipelineMode_When_FlagDisabled is the
// default-behavior guard: with the flag left at its default (off), an item
// created with no explicit pipeline_mode still gets "" — zero behavior change
// for every item until an operator deliberately opts in.
func TestCreateBacklogItem_should_NotDefaultPipelineMode_When_FlagDisabled(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	svc := newBacklogService(t)

	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item with no explicit pipeline mode, flag off",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.PipelineMode)
	assert.Equal(t, "", *resp.Msg.Item.PipelineMode)
}

// TestCreateBacklogItem_should_RespectExplicitPipelineMode_When_FlagEnabledButFieldSet
// proves the flag never overrides an explicit caller choice — including an
// explicit empty string, which must still mean "flat default pipeline", not
// "unset, please apply the sdd default".
func TestCreateBacklogItem_should_RespectExplicitPipelineMode_When_FlagEnabledButFieldSet(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(featureflags.SddDefaultPipelineFlagName, true))
	svc := newBacklogService(t)

	quick := "quick"
	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item explicitly using quick mode",
		PipelineMode: &quick,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.PipelineMode)
	assert.Equal(t, "quick", *resp.Msg.Item.PipelineMode, "explicit pipeline_mode must never be overridden by the sdd-default flag")

	empty := ""
	resp2, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item explicitly requesting the flat default pipeline",
		PipelineMode: &empty,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp2.Msg.Item.PipelineMode)
	assert.Equal(t, "", *resp2.Msg.Item.PipelineMode, "explicit empty pipeline_mode must mean the flat default, not the sdd default")
}

// ─── category (docs/tasks/backlog-feature-improvement.md, recommended action #5) ──

// TestCreateBacklogItem_should_DefaultCategoryToEmpty_When_FieldOmitted is the
// default-behavior guard: an item created without an explicit category must
// come back uncategorized ("").
func TestCreateBacklogItem_should_DefaultCategoryToEmpty_When_FieldOmitted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item without a category",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.Category)
	assert.Equal(t, "", *resp.Msg.Item.Category)
}

// TestCreateBacklogItem_should_PersistCategory_When_FieldSet is the round-trip
// case for an explicitly-set, valid category.
func TestCreateBacklogItem_should_PersistCategory_When_FieldSet(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	bugfix := "bugfix"
	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:    "item with a category",
		Category: &bugfix,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.Category)
	assert.Equal(t, "bugfix", *resp.Msg.Item.Category)
}

// TestCreateBacklogItem_should_RejectInvalidCategory_When_UnknownValueProvided
// verifies CreateBacklogItem rejects any category outside the 4-value enum
// (plus empty) with CodeInvalidArgument, mirroring how other enum-shaped
// fields are validated in this service.
func TestCreateBacklogItem_should_RejectInvalidCategory_When_UnknownValueProvided(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	bogus := "not-a-real-category"
	_, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:    "item with a bogus category",
		Category: &bogus,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestUpdateBacklogItem_should_LeaveCategoryUntouched_When_FieldOmitted is the
// presence-gating regression guard: an UpdateBacklogItem request that omits
// category entirely (req.Msg.Category == nil) must never clobber the item's
// existing stored category back to "".
func TestUpdateBacklogItem_should_LeaveCategoryUntouched_When_FieldOmitted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	bugfix := "bugfix"
	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:    "item using bugfix category",
		Category: &bugfix,
	}))
	require.NoError(t, err)
	require.NotNil(t, created.Msg.Item.Category)
	require.Equal(t, "bugfix", *created.Msg.Item.Category)

	// category is deliberately left unset (nil) on this request.
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId: created.Msg.Item.Id,
		Title:  "renamed item",
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.Category)
	assert.Equal(t, "bugfix", *updated.Msg.Item.Category, "omitted category must not clobber the item's existing category")
}

// TestUpdateBacklogItem_should_UpdateCategory_When_FieldSet proves the other
// half of presence-gating: an explicitly-present category value is honored.
func TestUpdateBacklogItem_should_UpdateCategory_When_FieldSet(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item with no category yet",
	}))
	require.NoError(t, err)

	feature := "feature"
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   created.Msg.Item.Id,
		Category: &feature,
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.Category)
	assert.Equal(t, "feature", *updated.Msg.Item.Category)
}

// TestUpdateBacklogItem_should_RejectInvalidCategory_When_UnknownValueProvided
// mirrors the create-side validation guard for the update path.
func TestUpdateBacklogItem_should_RejectInvalidCategory_When_UnknownValueProvided(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item to attempt a bogus category update on",
	}))
	require.NoError(t, err)

	bogus := "not-a-real-category"
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   created.Msg.Item.Id,
		Category: &bogus,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// ─── cost_budget_threshold_usd (Epic 4.2/5.3, backlog-stage-execution-costs) ──

// TestCreateBacklogItem_should_LeaveCostBudgetThresholdUnset_When_FieldOmitted
// is the default-behavior guard: an item created without an explicit
// threshold must come back with no threshold configured (nil, distinct from
// 0.0 — see BacklogItem.cost_budget_threshold_usd's doc comment).
func TestCreateBacklogItem_should_LeaveCostBudgetThresholdUnset_When_FieldOmitted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item without a budget threshold",
	}))
	require.NoError(t, err)
	assert.Nil(t, resp.Msg.Item.CostBudgetThresholdUsd)
}

// TestCreateBacklogItem_should_PersistCostBudgetThreshold_When_FieldSet is the
// round-trip case for an explicitly-set threshold at creation time.
func TestCreateBacklogItem_should_PersistCostBudgetThreshold_When_FieldSet(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	threshold := 5.00
	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:                  "item with a budget threshold",
		CostBudgetThresholdUsd: &threshold,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item.CostBudgetThresholdUsd)
	assert.Equal(t, 5.00, *resp.Msg.Item.CostBudgetThresholdUsd)
}

// TestUpdateBacklogItem_should_LeaveCostBudgetThresholdUntouched_When_FieldOmitted
// is the presence-gating regression guard: an UpdateBacklogItem request that
// omits cost_budget_threshold_usd entirely must never clobber the item's
// existing stored threshold back to unset.
func TestUpdateBacklogItem_should_LeaveCostBudgetThresholdUntouched_When_FieldOmitted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	threshold := 5.00
	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:                  "item with a budget threshold",
		CostBudgetThresholdUsd: &threshold,
	}))
	require.NoError(t, err)
	require.NotNil(t, created.Msg.Item.CostBudgetThresholdUsd)
	require.Equal(t, 5.00, *created.Msg.Item.CostBudgetThresholdUsd)

	// cost_budget_threshold_usd is deliberately left unset (nil) on this request.
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId: created.Msg.Item.Id,
		Title:  "renamed item",
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.CostBudgetThresholdUsd)
	assert.Equal(t, 5.00, *updated.Msg.Item.CostBudgetThresholdUsd, "omitted cost_budget_threshold_usd must not clobber the item's existing threshold")
}

// TestUpdateBacklogItem_should_SetAndRoundTripCostBudgetThreshold_When_FieldSet
// is Story 4.2.1's own AC, closed at the RPC layer by this epic: an
// UpdateBacklogItem(cost_budget_threshold_usd: 5.00) call actually persists
// and round-trips through a subsequent GetBacklogItem — not just through the
// mutating call's own response.
func TestUpdateBacklogItem_should_SetAndRoundTripCostBudgetThreshold_When_FieldSet(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item with no threshold yet",
	}))
	require.NoError(t, err)
	require.Nil(t, created.Msg.Item.CostBudgetThresholdUsd)

	threshold := 5.00
	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:                 created.Msg.Item.Id,
		CostBudgetThresholdUsd: &threshold,
	}))
	require.NoError(t, err)
	require.NotNil(t, updated.Msg.Item.CostBudgetThresholdUsd)
	assert.Equal(t, 5.00, *updated.Msg.Item.CostBudgetThresholdUsd)

	got, err := svc.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{
		ItemId: created.Msg.Item.Id,
	}))
	require.NoError(t, err)
	require.NotNil(t, got.Msg.Item.CostBudgetThresholdUsd, "threshold must round-trip through a fresh GetBacklogItem, not just the UpdateBacklogItem response")
	assert.Equal(t, 5.00, *got.Msg.Item.CostBudgetThresholdUsd)
}

// ─── auto_create_pr policy flag (opt-in "auto-create PR on Complete") ─────────

// TestCreateBacklogItem_should_DefaultAutoCreatePrToFalse_When_FieldOmitted is the
// default-behavior guard for the opt-in AutoCreatePR policy — an item created
// without the flag must not have it silently enabled.
func TestCreateBacklogItem_should_DefaultAutoCreatePrToFalse_When_FieldOmitted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	resp, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item without auto-create-pr",
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.Item.AutoCreatePr)
}

// TestCreateBacklogItem_should_PersistAutoCreatePr_When_FieldSetTrue verifies
// CreateBacklogItem persists an explicitly-enabled auto_create_pr flag, and
// UpdateBacklogItem round-trips it (unconditional-bool-wrap pattern, same as
// SkipReviewGate/SkipPlanning/AutoSpawnSession).
func TestCreateBacklogItem_should_PersistAutoCreatePr_When_FieldSetTrue(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item with auto-create-pr",
		AutoCreatePr: true,
	}))
	require.NoError(t, err)
	assert.True(t, created.Msg.Item.AutoCreatePr)

	updated, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:       created.Msg.Item.Id,
		AutoCreatePr: true,
	}))
	require.NoError(t, err)
	assert.True(t, updated.Msg.Item.AutoCreatePr, "UpdateBacklogItem must persist auto_create_pr")
}

// TestTransitionBacklogItemStatus_should_BlockDone_When_PrURLSetButCommitNotOnMain is
// the regression test for the bug Tyler reported: an item could reach "done" once a
// PrURL existed at all, regardless of whether that PR was ever actually merged — an
// open, unmerged PR still has PrURL set, so it silently satisfied the old guard.
func TestTransitionBacklogItemStatus_should_BlockDone_When_PrURLSetButCommitNotOnMain(t *testing.T) {
	_, repoPath := setupPRFixSyncRepo(t)

	// A commit that exists only on a feature branch — never merged anywhere —
	// mirroring a PR that was opened but never actually merged.
	svctest.RunGitTestCmd(t, repoPath, "checkout", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "feature.txt"), []byte("unshipped work\n"), 0o644))
	svctest.RunGitTestCmd(t, repoPath, "add", "feature.txt")
	svctest.RunGitTestCmd(t, repoPath, "commit", "-m", "work that never actually merged")

	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "item with an open, unmerged PR",
		RepoPath: repoPath,
		Status:   string(domain.BacklogStatusReview),
		PrURL:    "https://github.com/example/repo/pull/999", // set, but the PR was never merged
	})
	require.NoError(t, err)

	// A PASS review verdict, so the failure below is unambiguously the code-on-main
	// gate (ErrCodeNotOnMain), not the separate, already-covered verdict gate.
	_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session",
		SessionRole: instance.SessionRoleReview,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome: domain.ReviewVerdictPass,
	})
	require.NoError(t, err)

	// repoPath is checked out on "feature" right now (the unshipped commit) —
	// use it as the work session's own worktree path so isCodeShippedToMain
	// resolves the commit from its live HEAD (mirrors production), not a
	// stale LastCommitSha field.
	attachPRFixWorkSession(t, storage, repo, item, "unmerged-work-session", repoPath, repoPath, "feature")

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "done",
	}))
	require.Error(t, err, "an item whose only PR was never merged must not reach done just because PrURL is set")
	assert.Contains(t, err.Error(), "must actually be on main")

	fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReview), fetched.Status, "the item must stay in review, not silently reach done")

	// Now actually merge the commit to main — the item must be allowed to reach
	// done once the code is verifiably shipped.
	svctest.RunGitTestCmd(t, repoPath, "checkout", "main")
	svctest.RunGitTestCmd(t, repoPath, "merge", "--no-edit", "feature")

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "done",
	}))
	require.NoError(t, err, "once the commit is actually merged to main, done must be allowed")

	fetched, err = storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusDone), fetched.Status)
}

// TestTransitionBacklogItemStatus_should_BlockDone_When_PrPendingWithConflictedPR
// is the regression test for the live incident this guard was extended to catch:
// TransitionGuard previously only matched from==review, so a pr_pending item
// (already past review, sitting on an open, unmerged, conflicted PR) could be
// marked done via a bare TransitionBacklogItemStatus("done") call — e.g. a
// human clicking "Approve" without noticing the PR had a merge conflict — with
// no verdict/shipped-code check at all. Once done, the item became permanently
// invisible to ReconcilePRPending (which only polls pr_pending-status items),
// orphaning the real GitHub PR from any further conflict/CI monitoring. The
// fix widens the guard to `to == done` regardless of from, reusing the exact
// git-ancestry fixture pattern from
// TestTransitionBacklogItemStatus_should_BlockDone_When_PrURLSetButCommitNotOnMain.
func TestTransitionBacklogItemStatus_should_BlockDone_When_PrPendingWithConflictedPR(t *testing.T) {
	_, repoPath := setupPRFixSyncRepo(t)

	// A commit that exists only on a feature branch — mirroring a PR that's
	// still open (and, in the real incident, conflicted) rather than merged.
	svctest.RunGitTestCmd(t, repoPath, "checkout", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "feature.txt"), []byte("unshipped work\n"), 0o644))
	svctest.RunGitTestCmd(t, repoPath, "add", "feature.txt")
	svctest.RunGitTestCmd(t, repoPath, "commit", "-m", "work behind an open, conflicted PR")

	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "item with an open, conflicted PR",
		RepoPath: repoPath,
		Status:   string(domain.BacklogStatusPRPending),
		PrURL:    "https://github.com/example/repo/pull/172",
		PrNumber: 172,
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session",
		SessionRole: instance.SessionRoleReview,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome: domain.ReviewVerdictPass,
	})
	require.NoError(t, err)

	// repoPath is checked out on "feature" right now (the unshipped commit) —
	// use it as the work session's own worktree path so isCodeShippedToMain
	// resolves the commit from its live HEAD, not a stale LastCommitSha field.
	attachPRFixWorkSession(t, storage, repo, item, "unmerged-work-session", repoPath, repoPath, "feature")

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "done",
	}))
	require.Error(t, err, "a pr_pending item whose PR was never merged must not reach done")
	assert.Contains(t, err.Error(), "must actually be on main")

	fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusPRPending), fetched.Status,
		"the item must stay in pr_pending — where ReconcilePRPending can still see and fix it — not silently reach done")
}

// TestTransitionBacklogItemStatus_should_ReturnFailedPrecondition_When_ReviewToReadyBlockedByPassVerdict
// is the RPC-layer regression test for AC5: a review→ready (and pr_pending→ready)
// transition blocked by TransitionGuard's PASS-verdict-without-override guard must
// map to connect.CodeFailedPrecondition — a business-rule gate the caller can react
// to (e.g. by supplying override_reason) — not connect.CodeInvalidArgument, which
// would incorrectly signal a malformed request.
func TestTransitionBacklogItemStatus_should_ReturnFailedPrecondition_When_ReviewToReadyBlockedByPassVerdict(t *testing.T) {
	t.Parallel()
	for _, from := range []domain.BacklogStatus{domain.BacklogStatusReview, domain.BacklogStatusPRPending} {
		t.Run(string(from), func(t *testing.T) {
			t.Parallel()
			svc := newBacklogService(t)
			storage := svc.storage

			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title:  "item with a passing review verdict",
				Status: string(from),
			})
			require.NoError(t, err)

			_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
				ItemID:      item.ID,
				SessionUUID: "review-session-pass-verdict",
				SessionRole: instance.SessionRoleReview,
			}, backlogdto.ReviewVerdictData{
				OverallOutcome: domain.ReviewVerdictPass,
			})
			require.NoError(t, err)

			_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
				ItemId:       item.ID,
				TargetStatus: string(domain.BacklogStatusReady),
			}))
			require.Error(t, err, "a PASS-verdict item must not reach ready without an override_reason")
			assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err),
				"a business-rule guard failure must map to FailedPrecondition, not InvalidArgument")

			fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
			require.NoError(t, err)
			assert.Equal(t, string(from), fetched.Status, "the blocked transition must not change the item's status")
		})
	}
}

// TestTransitionBacklogItemStatus_should_ReturnFailedPrecondition_When_ReviewToReadyBlockedByPassVerdict.
// AC2 (RPC-layer): the same transition succeeds once override_reason is supplied.
func TestTransitionBacklogItemStatus_should_Allow_When_ReviewToReadyHasOverrideReason(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	storage := svc.storage

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item with a passing review verdict and an override",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session-pass-verdict-override",
		SessionRole: instance.SessionRoleReview,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome: domain.ReviewVerdictPass,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         item.ID,
		TargetStatus:   string(domain.BacklogStatusReady),
		OverrideReason: "manually reviewed, shipping without the automated gate",
	}))
	require.NoError(t, err, "override_reason must let a PASS-verdict item proceed to ready")

	fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReady), fetched.Status)
}

// TestTransitionBacklogItemStatus_should_BlockDone_When_LastCommitShaIsStaleBaseSeed
// is the direct regression test for the 2026-07-21 false-done bug found via the
// archived-items audit: ItemSession.LastCommitSha is only ever seeded once at
// session spawn with the pre-work base SHA (UpdateItemSessionGitActivity's
// callers all pass baseSHA — see resolveLatestWorkCommit's doc comment) and
// never updated as the agent commits real work. A base SHA is, by
// construction, always an ancestor of main, so trusting LastCommitSha as "the
// agent's latest commit" made isCodeShippedToMain trivially true regardless
// of whether real work ever shipped — confirmed live: archived items
// 693c2700, 61684863, and 40cf8885 were all approved as "shipped" by this
// gate despite having real, unmerged work and no PR ever opened. This test
// sets LastCommitSha to the shipped mainSHA (the stale-but-plausible value
// spawn seeding actually produces) while the work session's real worktree
// HEAD sits on an unshipped "feature" commit, and asserts the item is still
// correctly blocked from reaching done.
func TestTransitionBacklogItemStatus_should_BlockDone_When_LastCommitShaIsStaleBaseSeed(t *testing.T) {
	originDir, repoPath := setupPRFixSyncRepo(t)
	mainSHA := strings.TrimSpace(svctest.RunGitTestCmd(t, originDir, "rev-parse", "HEAD"))

	svctest.RunGitTestCmd(t, repoPath, "checkout", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "feature.txt"), []byte("unshipped work\n"), 0o644))
	svctest.RunGitTestCmd(t, repoPath, "add", "feature.txt")
	svctest.RunGitTestCmd(t, repoPath, "commit", "-m", "work that never actually merged")

	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "item with a stale shipped-looking LastCommitSha",
		RepoPath: repoPath,
		Status:   string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	// A PASS review verdict, so the failure below is unambiguously the
	// code-on-main gate, not the separate verdict-required gate.
	_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session",
		SessionRole: instance.SessionRoleReview,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome: domain.ReviewVerdictPass,
	})
	require.NoError(t, err)

	// repoPath is checked out on "feature" right now (the unshipped commit) —
	// use it as the work session's own worktree path.
	attachPRFixWorkSession(t, storage, repo, item, "stale-base-seed-work-session", repoPath, repoPath, "feature")

	// Exactly what real spawn-time seeding writes: the base SHA (here,
	// mainSHA itself — always shipped), not the agent's actual latest commit.
	sessions, err := storage.ListItemSessions(t.Context(), item.ID)
	require.NoError(t, err)
	var workSessionID string
	for _, is := range sessions {
		if is.Role == string(instance.SessionRoleWork) {
			workSessionID = is.ID
		}
	}
	require.NotEmpty(t, workSessionID, "expected a work-role session to exist")
	require.NoError(t, repo.UpdateItemSessionGitActivity(t.Context(), workSessionID, mainSHA, "", time.Now(), 0))

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "done",
	}))
	require.Error(t, err, "a stale base-seeded LastCommitSha that happens to be on main must NOT be trusted as proof of shipped work")
	assert.Contains(t, err.Error(), "must actually be on main")

	fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReview), fetched.Status,
		"the item must stay in review based on the worktree's real HEAD, not the stale LastCommitSha")
}

// ─── work-session archival on terminal transition (backlog session accumulation bug) ──

// TestTransitionBacklogItemStatus_should_ArchiveWorkSessions_When_ItemReachesDone is
// the regression test for the bug where backlog work sessions accumulated forever in
// the session list even after their item finished — the session archival mechanism
// (see docs/tasks/workflow-history-and-archiving.md) was built exclusively for the
// Workflow feature and was never wired to backlog work sessions. A transition into
// "done" must now archive every work-role session for the item via the injected
// SessionStopper (mirrors cleanupItemWorktrees, which already runs at this call site).
func TestTransitionBacklogItemStatus_should_ArchiveWorkSessions_When_ItemReachesDone(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item reaching done",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "work-session-to-archive",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         item.ID,
		TargetStatus:   "done",
		OverrideReason: "test: bypass verdict gate",
	}))
	require.NoError(t, err)

	assert.Contains(t, stopper.ArchivedUUIDs, "work-session-to-archive",
		"reaching done must archive the item's work session so it stops accumulating in the session list")
}

// TestTransitionBacklogItemStatus_should_ArchiveWorkSessions_When_ItemArchived mirrors
// the done case above for the "archived" terminal status.
func TestTransitionBacklogItemStatus_should_ArchiveWorkSessions_When_ItemArchived(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item being archived",
		Status: string(domain.BacklogStatusIdea),
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "idea-work-session-to-archive",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "archived",
	}))
	require.NoError(t, err)

	assert.Contains(t, stopper.ArchivedUUIDs, "idea-work-session-to-archive",
		"archiving an item must archive its work session(s) too")
}

// TestTransitionBacklogItemStatus_should_NotArchiveWorkSessions_When_TransitionIsNotTerminal
// guards against over-eager archival: a non-terminal transition (e.g. ready->in_progress)
// must not touch any work session.
func TestTransitionBacklogItemStatus_should_NotArchiveWorkSessions_When_TransitionIsNotTerminal(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "item mid-flight",
		Status:       string(domain.BacklogStatusReady),
		SkipPlanning: true,
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "in-flight-work-session",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "in_progress",
	}))
	require.NoError(t, err)

	assert.Empty(t, stopper.ArchivedUUIDs, "a non-terminal transition must not archive any work session")
}

// ─── live-session teardown on backward-to-ready transition (Epic 1.2) ─────────
//
// pitfalls.md §1: nothing stopped a live work/review session when an item was
// sent backward to ready, letting it keep running against a now-superseded
// plan and later block the next spawn via hasActiveWorkSession.

// TestTransitionBacklogItemStatus_should_StopLiveWorkSession_When_SentBackToReady
// is table-driven over all four live source statuses, so a regression that
// narrows the teardown's `if` condition (e.g. to just review) is caught.
func TestTransitionBacklogItemStatus_should_StopLiveWorkSession_When_SentBackToReady(t *testing.T) {
	t.Parallel()
	for _, from := range []domain.BacklogStatus{
		domain.BacklogStatusInProgress, domain.BacklogStatusReview, domain.BacklogStatusPRPending, domain.BacklogStatusDone,
	} {
		t.Run(string(from), func(t *testing.T) {
			t.Parallel()
			storage := svctest.CreateTestStorage(t)
			svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
			stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
			svc.SetSessionStopper(stopper)

			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title:  "item sent back to ready",
				Status: string(from),
			})
			require.NoError(t, err)

			_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
				ItemID:      item.ID,
				SessionUUID: "work-live-1",
				SessionRole: instance.SessionRoleWork,
			})
			require.NoError(t, err)

			_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
				ItemId:         item.ID,
				TargetStatus:   string(domain.BacklogStatusReady),
				OverrideReason: "missed the mobile layout, redo with touch targets",
			}))
			require.NoError(t, err)

			assert.Contains(t, stopper.StoppedUUIDs, "work-live-1",
				"a backward transition to ready must stop the item's live work session")

			fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
			require.NoError(t, err)
			assert.Equal(t, string(domain.BacklogStatusReady), fetched.Status)
		})
	}
}

// TestTransitionBacklogItemStatus_should_StopLiveWorkSession_When_PassVerdictPresentAndOverrideReasonSet
// proves the teardown fires correctly even when the real ErrVerdictClearRequiredForReady
// guard is in play, not just in a case engineered to avoid it — the exact shape
// handleSendBackWithFeedback produces in production (feedback text doubles as
// override_reason). The complementary "fails without an override reason" half of
// this guard is already covered by
// TestTransitionBacklogItemStatus_should_ReturnFailedPrecondition_When_ReviewToReadyBlockedByPassVerdict.
func TestTransitionBacklogItemStatus_should_StopLiveWorkSession_When_PassVerdictPresentAndOverrideReasonSet(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item with a passing review verdict and a live work session",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSessionWithVerdict(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session-pass-verdict",
		SessionRole: instance.SessionRoleReview,
	}, backlogdto.ReviewVerdictData{
		OverallOutcome: domain.ReviewVerdictPass,
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "work-live-1",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         item.ID,
		TargetStatus:   string(domain.BacklogStatusReady),
		OverrideReason: "missed the mobile layout, redo with touch targets",
	}))
	require.NoError(t, err, "override_reason must let a PASS-verdict item proceed to ready")

	assert.Contains(t, stopper.StoppedUUIDs, "work-live-1",
		"the guard-bypass path and the teardown path must compose correctly")
}

// TestTransitionBacklogItemStatus_should_NotStopLiveWorkSession_When_TransitionIsNotBackwardToReady
// guards against over-eager teardown: a forward or unrelated transition must not
// touch any live work session (mirrors
// TestTransitionBacklogItemStatus_should_NotArchiveWorkSessions_When_TransitionIsNotTerminal
// for the new teardown block).
func TestTransitionBacklogItemStatus_should_NotStopLiveWorkSession_When_TransitionIsNotBackwardToReady(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "item moving forward from ready",
		Status:       string(domain.BacklogStatusReady),
		SkipPlanning: true,
	})
	require.NoError(t, err)

	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "work-forward-1",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: "in_progress",
	}))
	require.NoError(t, err)

	assert.NotContains(t, stopper.StoppedUUIDs, "work-forward-1",
		"a forward or unrelated transition must not trigger the live-session teardown")
}

// TestTransitionBacklogItemStatus_should_StillTransition_When_LiveSessionTeardownFails
// is the pre-mortem P1 #2 regression: a teardown failure
// (sessionStopper.StopSessionByUUID erroring) must never block the transition, and
// the session row must still be marked ended so it doesn't stay stuck "live" in the
// DB — best-effort semantics, since blocking the send-back on a teardown failure
// would be strictly worse for the operator than a best-effort continue.
func TestTransitionBacklogItemStatus_should_StillTransition_When_LiveSessionTeardownFails(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	stopper := &svctest.MockSessionStopper{LiveUUIDs: map[string]bool{}, StopperErr: errors.New("tmux teardown failed")}
	svc.SetSessionStopper(stopper)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item whose live session teardown fails",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	is, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "work-live-1",
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         item.ID,
		TargetStatus:   string(domain.BacklogStatusReady),
		OverrideReason: "missed the mobile layout, redo with touch targets",
	}))
	require.NoError(t, err, "a teardown failure must not block the transition")

	fetched, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReady), fetched.Status)

	assert.Contains(t, stopper.StoppedUUIDs, "work-live-1", "the stop must still be attempted")

	sessions, err := storage.ListItemSessions(t.Context(), item.ID)
	require.NoError(t, err)
	var fetchedIS *backlogdto.ItemSessionSummary
	for i := range sessions {
		if sessions[i].ID == is.ID {
			fetchedIS = &sessions[i]
		}
	}
	require.NotNil(t, fetchedIS, "expected the created ItemSession to still exist")
	assert.NotNil(t, fetchedIS.EndedAt, "the session row must still be marked ended even though the tmux teardown failed")
}

// ─── SubmitManualReview PASS→done guard (2026-07-18 finding) ──────────────────
//
// docs/tasks/backlog-feature-improvement.md's 2026-07-18 update: SubmitManualReview
// transitions review->done via the storage layer directly
// (s.storage.TransitionBacklogItemStatus), bypassing the guarded
// TransitionBacklogItemStatus RPC handler's ErrPRRequired check entirely. These
// tests cover both the pre-existing intended behavior (nothing to ship — PASS
// still marks done) and the guard itself (unshipped code — stays in review),
// via the same isCodeShippedToMain check the RPC handler uses (see
// TestTransitionBacklogItemStatus_should_BlockDone_When_PrURLSetButCommitNotOnMain
// above for the underlying git-ancestry fixture pattern reused here).

// TestSubmitManualReview_PassNoUnshippedCode_TransitionsToDone is the happy-path
// regression test: an item with no work-session commits (nothing to ship) must
// still auto-transition straight to done on a PASS manual review, matching the
// pre-existing behavior this guard must not regress.
func TestSubmitManualReview_PassNoUnshippedCode_TransitionsToDone(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(middleware.ContextWithOwnerSession(t.Context()), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title:        "item with nothing to ship",
		SkipPlanning: true,
		AcceptanceCriteria: []*sessionv1.AcCriterion{
			{Index: 0, Text: "test", Status: "pending"},
		},
	}))
	require.NoError(t, err)
	itemID := created.Msg.Item.Id

	for _, status := range []string{
		string(domain.BacklogStatusReady),
		string(domain.BacklogStatusInProgress),
		string(domain.BacklogStatusReview),
	} {
		_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
			ItemId:       itemID,
			TargetStatus: status,
		}))
		require.NoError(t, err)
	}

	resp, err := svc.SubmitManualReview(t.Context(), connect.NewRequest(&sessionv1.SubmitManualReviewRequest{
		ItemId:         itemID,
		OverallOutcome: "PASS",
		Summary:        "looks good",
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusDone), resp.Msg.Item.Status,
		"PASS manual review with nothing to ship should still auto-transition to done")
	assert.Equal(t, []string{domain.EndReasonClean}, endReasons(t, svc.storage, itemID, string(instance.SessionRoleReview)))
}

// TestSubmitManualReview_PassWithUnshippedCode_StaysInReviewForShipPR is the
// regression test for the guard itself: a PASS manual review must not mark an
// item done while its work session's commit was never actually merged to main —
// mirrors TestTransitionBacklogItemStatus_should_BlockDone_When_PrURLSetButCommitNotOnMain's
// fixture (a real feature-branch commit, verified via isCodeShippedToMain), but
// through SubmitManualReview's own storage-layer transition instead of the RPC
// handler, to prove this call site is wired to the same guard.
func TestSubmitManualReview_PassWithUnshippedCode_StaysInReviewForShipPR(t *testing.T) {
	_, repoPath := setupPRFixSyncRepo(t)

	svctest.RunGitTestCmd(t, repoPath, "checkout", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(repoPath, "feature.txt"), []byte("unshipped work\n"), 0o644))
	svctest.RunGitTestCmd(t, repoPath, "add", "feature.txt")
	svctest.RunGitTestCmd(t, repoPath, "commit", "-m", "work that never actually merged")

	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:    "item with unshipped code",
		RepoPath: repoPath,
		Status:   string(domain.BacklogStatusInProgress),
	})
	require.NoError(t, err)

	// repoPath is checked out on "feature" right now (the unshipped commit) —
	// use it as the work session's own worktree path so isCodeShippedToMain
	// resolves the commit from its live HEAD, not a stale LastCommitSha field.
	attachPRFixWorkSession(t, storage, repo, item, "work-session-uuid", repoPath, repoPath, "feature")

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: string(domain.BacklogStatusReview),
	}))
	require.NoError(t, err)

	resp, err := svc.SubmitManualReview(t.Context(), connect.NewRequest(&sessionv1.SubmitManualReviewRequest{
		ItemId:         item.ID,
		OverallOutcome: "PASS",
		Summary:        "looks good",
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusReview), resp.Msg.Item.Status,
		"PASS manual review whose work-session commit was never merged to main must stay in review for the Ship PR action")
}

// ─── Manual PR association (pr_url/pr_number on UpdateBacklogItemRequest) ─────
//
// The "escape hatch" for a backlog item whose real fix shipped via an
// out-of-band worktree with no item_sessions link, so report_pr_created was
// never even callable for it (see item 4c71d3a3-1dd5-4d82-86ec-694a98835d2f in
// the ticket this feature closes).

// TestUpdateBacklogItem_should_RejectPrFields_When_OnlyOneOfPairSet is the
// presence-gating guard: pr_url/pr_number must be set together or not at all.
func TestUpdateBacklogItem_should_RejectPrFields_When_OnlyOneOfPairSet(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item to attempt a half-set PR pair on",
	}))
	require.NoError(t, err)

	url := "https://github.com/tstapler/stapler-squad/pull/320"
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId: created.Msg.Item.Id,
		PrUrl:  &url,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	num := int32(320)
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   created.Msg.Item.Id,
		PrNumber: &num,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestUpdateBacklogItem_should_RejectPrUrl_When_NotRecognizableGitHubPRURL covers
// a malformed/non-PR URL — rejected before any storage write.
func TestUpdateBacklogItem_should_RejectPrUrl_When_NotRecognizableGitHubPRURL(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item to attempt a bogus PR url on",
	}))
	require.NoError(t, err)

	url := "not-a-url"
	num := int32(320)
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   created.Msg.Item.Id,
		PrUrl:    &url,
		PrNumber: &num,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestUpdateBacklogItem_should_RejectPrNumber_When_MismatchedAgainstUrl covers a
// typo'd pr_number that disagrees with the PR number embedded in pr_url.
func TestUpdateBacklogItem_should_RejectPrNumber_When_MismatchedAgainstUrl(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	created, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "item to attempt a mismatched PR number on",
	}))
	require.NoError(t, err)

	url := "https://github.com/tstapler/stapler-squad/pull/320"
	num := int32(7)
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   created.Msg.Item.Id,
		PrUrl:    &url,
		PrNumber: &num,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestUpdateBacklogItem_should_AssociatePrAndTransitionToPrPending_When_ItemInReview
// is the happy path: an operator links an already-existing PR to an item
// stuck in review, with no live linked session — the item moves to
// pr_pending and a success notification fires (criterion 8).
func TestUpdateBacklogItem_should_AssociatePrAndTransitionToPrPending_When_ItemInReview(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	bus := events.NewEventBus(10)
	defer bus.Close()
	svc.SetEventBus(bus)

	sub, subID := bus.Subscribe(t.Context())
	defer bus.Unsubscribe(subID)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item stuck in review with an out-of-band PR",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	url := "https://github.com/tstapler/stapler-squad/pull/320"
	num := int32(320)
	resp, err := svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   item.ID,
		PrUrl:    &url,
		PrNumber: &num,
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusPRPending), resp.Msg.Item.Status)
	assert.Equal(t, url, resp.Msg.Item.PrUrl)
	assert.Equal(t, num, resp.Msg.Item.PrNumber)

	select {
	case evt := <-sub:
		assert.Equal(t, events.EventNotification, evt.Type, "a successful manual PR association must notify, not write silently")
	case <-time.After(time.Second):
		t.Fatal("expected a notification event for the manual PR association")
	}
}

// TestUpdateBacklogItem_should_RejectPrAssociation_When_ItemNotInReview verifies
// the distinguishable-error requirement (criterion 3): associating a PR on an
// item outside "review" must fail clearly, not with a generic CAS error, and
// must not corrupt state.
func TestUpdateBacklogItem_should_RejectPrAssociation_When_ItemNotInReview(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item mid-flight, not in review",
		Status: string(domain.BacklogStatusInProgress),
	})
	require.NoError(t, err)

	url := "https://github.com/tstapler/stapler-squad/pull/320"
	num := int32(320)
	_, err = svc.UpdateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
		ItemId:   item.ID,
		PrUrl:    &url,
		PrNumber: &num,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err),
		"must be a distinguishable FailedPrecondition, not the generic Aborted CAS error UpdateBacklogItem otherwise returns")

	final, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), final.Status, "rejected association must not corrupt the item's status")
	assert.Empty(t, final.PrURL, "rejected association must not partially write pr_url")
}

// ─── Status-override notification/audit trail (criterion 8) ───────────────────

// TestTransitionBacklogItemStatus_should_AppendNoteAndNotify_When_OverrideReasonSet
// verifies a manual override (override_reason set) leaves a visible audit
// trail — a progress note and a notification — rather than a silent write.
func TestTransitionBacklogItemStatus_should_AppendNoteAndNotify_When_OverrideReasonSet(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	bus := events.NewEventBus(10)
	defer bus.Close()
	svc.SetEventBus(bus)

	sub, subID := bus.Subscribe(t.Context())
	defer bus.Unsubscribe(subID)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item to manually force out of review",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	resp, err := svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         item.ID,
		TargetStatus:   string(domain.BacklogStatusInProgress),
		OverrideReason: "reviewer session zombied (#334) — unsticking manually",
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), resp.Msg.Item.Status)

	select {
	case evt := <-sub:
		assert.Equal(t, events.EventNotification, evt.Type, "a manual status override must notify, not write silently")
	case <-time.After(time.Second):
		t.Fatal("expected a notification event for the manual status override")
	}

	progressNotes, err := storage.ListProgressNotesForItem(t.Context(), item.ID)
	require.NoError(t, err)
	require.NotEmpty(t, progressNotes, "override reason must be recorded as a visible progress note")
	assert.Contains(t, progressNotes[len(progressNotes)-1].Note, "reviewer session zombied")
}

// TestTransitionBacklogItemStatus_should_NotNotify_When_NoOverrideReasonSet is the
// negative case: a routine (non-override) automated transition must not gain
// new notification noise — only manual overrides do.
func TestTransitionBacklogItemStatus_should_NotNotify_When_NoOverrideReasonSet(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	bus := events.NewEventBus(10)
	defer bus.Close()
	svc.SetEventBus(bus)

	sub, subID := bus.Subscribe(t.Context())
	defer bus.Unsubscribe(subID)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:        "item transitioned routinely",
		Status:       string(domain.BacklogStatusReady),
		SkipPlanning: true,
	})
	require.NoError(t, err)

	_, err = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:       item.ID,
		TargetStatus: string(domain.BacklogStatusInProgress),
	}))
	require.NoError(t, err)

	select {
	case evt := <-sub:
		t.Fatalf("routine (non-override) transition must not notify, got event type %v", evt.Type)
	case <-time.After(100 * time.Millisecond):
		// expected: no notification
	}
}

// ─── CAS safety under concurrency (criteria 7, 9) ──────────────────────────────

// TestTransitionBacklogItemStatus_should_FailCASForLoser_When_ConcurrentOverrideRaces
// verifies criterion 7: a manual override racing a concurrent automated
// transition on the same item must not silently clobber it — the loser gets a
// clean CAS failure.
func TestTransitionBacklogItemStatus_should_FailCASForLoser_When_ConcurrentOverrideRaces(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item racing an automated transition",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	var startBarrier sync.WaitGroup
	startBarrier.Add(1)

	var automatedErr error
	var overrideErr error

	wg.Add(2)
	go func() {
		defer wg.Done()
		startBarrier.Wait()
		_, automatedErr = storage.RawTransitionBacklogItemStatus(t.Context(), item.ID, domain.BacklogStatusPRPending, &backlogdto.BacklogItemPrecondition{
			ExpectedStatus: string(domain.BacklogStatusReview),
		}, instance.TriggeredBySystem)
	}()
	go func() {
		defer wg.Done()
		startBarrier.Wait()
		_, overrideErr = svc.TransitionBacklogItemStatus(t.Context(), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
			ItemId:         item.ID,
			TargetStatus:   string(domain.BacklogStatusInProgress),
			ExpectedStatus: string(domain.BacklogStatusReview),
			OverrideReason: "manual override racing automation",
		}))
	}()
	startBarrier.Done()
	wg.Wait()

	var successes, failures int
	for _, err := range []error{automatedErr, overrideErr} {
		switch {
		case err == nil:
			successes++
		case connect.CodeOf(err) == connect.CodeAborted, errors.Is(err, domain.ErrPreconditionFailed):
			failures++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, 1, successes, "exactly one writer should win the race")
	assert.Equal(t, 1, failures, "the loser must see a clean CAS failure, not a silent overwrite")

	final, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Contains(t, []string{string(domain.BacklogStatusPRPending), string(domain.BacklogStatusInProgress)}, final.Status,
		"final status must be exactly one writer's intended target, not a third bounced state")
}

// A true concurrent-race test for OverrideVerdict's CAS fix (criterion 9) was
// deliberately NOT kept here after two rounds of live CI failures exposed it
// as fundamentally unreliable, not just occasionally flaky:
//
//  1. A raw BacklogStatusEvent count can't be asserted unconditionally —
//     both racers' targets (in_progress, pr_pending) are legal from "review",
//     and pr_pending->in_progress is ALSO legal, so a sequential resolution
//     (no true overlap) can legitimately produce two real, valid events, not
//     just one. Confirmed live on a GitHub Actions runner.
//  2. Distinguishing "two legitimate sequential writes" from "the pre-fix
//     nil-precondition bug letting both racers clobber each other" by
//     checking causal continuity between events' FromStatus/ToStatus (sorted
//     by CreatedAt) is ALSO unreliable: recordStatusEvent's own time.Now()
//     call is a separate statement issued after its CAS write already
//     committed, so the audit log's CreatedAt ordering between two
//     independently-racing goroutines does not reliably reflect true commit
//     order. Confirmed live on CI: a second failure showed two admittedly
//     legitimate events (both correctly CAS-protected) in an order that
//     made them look non-causally-chained purely from log-write scheduling.
//
// Both failure modes stem from the same root cause identified early in this
// feature's development: this specific internal race window (between
// OverrideVerdict's own GetBacklogItem read and its TransitionBacklogItemStatus
// write) is only a few Go statements wide and cannot be forced to overlap
// deterministically, nor observed reliably after the fact, without a
// test-only synchronization hook in production code — not justified for
// this fix's scope. The underlying CAS mechanism itself IS deterministically
// regression-tested at the storage layer, without any of this ordering
// ambiguity, by TestTransitionBacklogItemStatus_should_FailCASForLoser_When_ConcurrentOverrideRaces
// above (same backlogdto.BacklogItemPrecondition type OverrideVerdict now
// builds) and by direct inspection: OverrideVerdict
// (server/services/backlog_service_lifecycle.go) now builds a real
// &backlogdto.BacklogItemPrecondition{ExpectedStatus, ExpectedUpdatedAt} from
// the freshly-loaded item immediately before its write, replacing the prior
// unconditional nil precondition — the same pattern its sibling
// TransitionBacklogItemStatus RPC handler already used.
//
// TestOverrideVerdict_should_TransitionSuccessfully_When_CalledOnce is the
// deterministic, non-racy regression guard: proves the new CAS precondition
// doesn't break the ordinary (non-concurrent) call path — e.g. a precondition
// built from the wrong field, or an off-by-one in from/to status, would fail
// even a single straight-line call.
func TestOverrideVerdict_should_TransitionSuccessfully_When_CalledOnce(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title:  "item for a single non-racing override",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	is, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "review-session-single-override",
		SessionRole: instance.SessionRoleReview,
	})
	require.NoError(t, err)

	resp, err := svc.OverrideVerdict(t.Context(), connect.NewRequest(&sessionv1.OverrideVerdictRequest{
		ItemSessionId:  is.ID,
		ToStatus:       string(domain.BacklogStatusInProgress),
		OverrideReason: "unsticking manually",
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusInProgress), resp.Msg.Item.Status)

	final, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	require.Len(t, final.StatusEvents, 1)
	assert.Equal(t, string(domain.BacklogStatusReview), final.StatusEvents[0].FromStatus)
	assert.Equal(t, string(domain.BacklogStatusInProgress), final.StatusEvents[0].ToStatus)
}

// disabledEdgeWorkflowEngine wraps the default WorkflowEngine but forces
// CanTransition to return false for exactly one from/to edge regardless of
// what the static validTransitions map says, simulating a
// ConfiguredWorkflowEngine (Epic 2.3) whose custom transition graph has had
// that edge removed. Shared by Story 2.1.1/2.1.2 (Epic 2.1) regression tests
// across this file and backlog_service_sync_test.go — both call sites must
// consult the injected engine, not session.CanTransitionBacklog directly.
type disabledEdgeWorkflowEngine struct {
	domain.WorkflowEngine
	deniedFrom, deniedTo domain.BacklogStatus
}

func (e disabledEdgeWorkflowEngine) CanTransition(from, to domain.BacklogStatus, fallback *domain.StageConfigSnapshot) bool {
	if from == e.deniedFrom && to == e.deniedTo {
		return false
	}
	return e.WorkflowEngine.CanTransition(from, to, fallback)
}

// newEnforcedGateService wires an Enforce-mode transition gate over a real
// ConfiguredWorkflowEngine seeded with the built-in stages, so a transition is
// decided by the stage graph an operator edits (OverrideVerdict and the other
// operator writers reach the engine through the gate, not through the service).
func newEnforcedGateService(t *testing.T) (*BacklogService, *session.Storage, *stagecfg.EntStageConfigRepository, *workflowengine.ConfiguredWorkflowEngine) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	ctx := t.Context()
	require.NoError(t, workflowengine.EnsureBuiltInWorkflowStages(ctx, storage.GetEntClient()))
	stageRepo := stagecfg.NewEntStageConfigRepository(storage.GetEntClient())
	cfg, err := workflowengine.NewConfiguredWorkflowEngine(stageRepo, stagecfg.NewEntGateSatisfactionRepository(storage.GetEntClient()), nil)
	require.NoError(t, err)
	sel := workflowengine.NewSwitchableWorkflowEngine(workflowengine.NewDefaultWorkflowEngine(), cfg, enforceEveryClass{})
	svc := NewBacklogService(storage, nil, nil, sel, nil, nil)
	require.NoError(t, storage.SetTransitionGate(sel, svc.TransitionDeniedReporter()))
	return svc, storage, stageRepo, cfg
}

func newOverrideVerdictItem(t *testing.T, storage *session.Storage, from domain.BacklogStatus) (*backlogdto.BacklogItemData, backlogdto.ItemSessionSummary) {
	t.Helper()
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "override verdict item", Status: string(from)})
	require.NoError(t, err)
	is, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "review-session-" + item.ID[:8], SessionRole: instance.SessionRoleReview,
	})
	require.NoError(t, err)
	return item, is
}

// TestOverrideVerdict_should_RefuseTransition_When_ConfiguredWorkflowEngineHasDisabledTheEdge
// is the Story 2.1.1 regression test, now through the gate: with Enforce on,
// OverrideVerdict must refuse an edge the operator disabled in the stage graph.
func TestOverrideVerdict_should_RefuseTransition_When_ConfiguredWorkflowEngineHasDisabledTheEdge(t *testing.T) {
	t.Parallel()
	svc, storage, stageRepo, cfg := newEnforcedGateService(t)
	ctx := t.Context()

	edges, err := stageRepo.ListAllTransitions(ctx, string(domain.BacklogStatusRefining))
	require.NoError(t, err)
	for _, e := range edges {
		if e.ToStageSlug == string(domain.BacklogStatusReady) {
			disabled := false
			_, err = stageRepo.UpdateTransition(ctx, e.ID, stagecfg.TransitionUpdateInput{Enabled: &disabled})
			require.NoError(t, err)
		}
	}
	require.NoError(t, cfg.InvalidateCache(ctx))
	require.False(t, workflowengine.IsSystemRequired(domain.BacklogStatusRefining, domain.BacklogStatusReady), "the edge must be one an operator can disable")

	item, is := newOverrideVerdictItem(t, storage, domain.BacklogStatusRefining)
	_, err = svc.OverrideVerdict(ctx, connect.NewRequest(&sessionv1.OverrideVerdictRequest{
		ItemSessionId:  is.ID,
		ToStatus:       string(domain.BacklogStatusReady),
		OverrideReason: "should be refused by the configured engine",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "override verdict recorded, but the item was not moved")

	final, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusRefining), final.Status, "item must stay at its original status when the engine refuses the transition")
}

// TestOverrideVerdict_should_AllowTransition_When_StaticMapWouldRefuseButEngineAllows
// is the inverse: it confirms the gate reads the configured graph and not the
// static map, using review->queued, which the static map forbids.
func TestOverrideVerdict_should_AllowTransition_When_StaticMapWouldRefuseButEngineAllows(t *testing.T) {
	t.Parallel()
	require.False(t, domain.CanTransitionBacklog(domain.BacklogStatusReview, domain.BacklogStatusQueued),
		"precondition: the static map must forbid review->queued for this test to prove anything")
	svc, storage, stageRepo, cfg := newEnforcedGateService(t)
	ctx := t.Context()
	_, err := stageRepo.CreateTransition(ctx, stagecfg.TransitionCreateInput{
		FromStageSlug: string(domain.BacklogStatusReview), ToStageSlug: string(domain.BacklogStatusQueued), Enabled: true,
	})
	require.NoError(t, err)
	require.NoError(t, cfg.InvalidateCache(ctx))

	_, is := newOverrideVerdictItem(t, storage, domain.BacklogStatusReview)
	resp, err := svc.OverrideVerdict(ctx, connect.NewRequest(&sessionv1.OverrideVerdictRequest{
		ItemSessionId:  is.ID,
		ToStatus:       string(domain.BacklogStatusQueued),
		OverrideReason: "allowed only because the configured graph permits it",
	}))
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusQueued), resp.Msg.Item.Status)
}

// ─── AddBacklogItemDependency RPC handler ──────────────────────────────────────

// TestAddBacklogItemDependency_should_PersistEdge_When_ItemsExistAndNoCycle is
// the RPC-level success path: given two real items and no cycle, the handler
// must persist the dependency and return the reloaded (blocked) item.
func TestAddBacklogItemDependency_should_PersistEdge_When_ItemsExistAndNoCycle(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	blocker, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "blocker item",
	}))
	require.NoError(t, err)
	blocked, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "blocked item",
	}))
	require.NoError(t, err)

	resp, err := svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: blocker.Msg.Item.Id,
		BlockedItemId: blocked.Msg.Item.Id,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Item)
	assert.Equal(t, blocked.Msg.Item.Id, resp.Msg.Item.Id)
}

// TestAddBacklogItemDependency_should_ReturnInvalidArgument_When_SelfDependency
// covers the handler's translation of backlogdto.ErrDependencyCycle (self-edges
// included) into connect.CodeInvalidArgument.
func TestAddBacklogItemDependency_should_ReturnInvalidArgument_When_SelfDependency(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	item, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "solo item",
	}))
	require.NoError(t, err)

	_, err = svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: item.Msg.Item.Id,
		BlockedItemId: item.Msg.Item.Id,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestAddBacklogItemDependency_should_ReturnInvalidArgument_When_EdgeWouldCloseCycle
// covers the handler's translation of a would-close-a-cycle error (distinct
// from the self-dependency case above) into connect.CodeInvalidArgument.
func TestAddBacklogItemDependency_should_ReturnInvalidArgument_When_EdgeWouldCloseCycle(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	a, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "a"}))
	require.NoError(t, err)
	b, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "b"}))
	require.NoError(t, err)

	_, err = svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: a.Msg.Item.Id,
		BlockedItemId: b.Msg.Item.Id,
	}))
	require.NoError(t, err)

	// The reverse edge would close a two-node cycle.
	_, err = svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: b.Msg.Item.Id,
		BlockedItemId: a.Msg.Item.Id,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestAddBacklogItemDependency_should_ReturnNotFound_When_BlockerItemMissing
// covers the handler's translation of domain.ErrNotFound into
// connect.CodeNotFound for a blocker id that does not exist.
func TestAddBacklogItemDependency_should_ReturnNotFound_When_BlockerItemMissing(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)

	blocked, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
		Title: "blocked item",
	}))
	require.NoError(t, err)

	_, err = svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: "00000000-0000-0000-0000-000000000000",
		BlockedItemId: blocked.Msg.Item.Id,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// TestAddBacklogItemDependency_should_ReturnUnavailable_When_StorageNotWired
// covers the handler's storage-nil guard.
func TestAddBacklogItemDependency_should_ReturnUnavailable_When_StorageNotWired(t *testing.T) {
	t.Parallel()
	svc := newBacklogServiceNilStorage()

	_, err := svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: "some-blocker",
		BlockedItemId: "some-blocked",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

// ─── Dependency visibility + Remove/List RPCs ──────────────────────────────────

func newDependencyPair(t *testing.T, svc *BacklogService) (blocker, blocked *sessionv1.BacklogItem) {
	t.Helper()
	a, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "A blocker"}))
	require.NoError(t, err)
	b, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "B dependent"}))
	require.NoError(t, err)
	_, err = svc.AddBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
		BlockerItemId: a.Msg.Item.Id,
		BlockedItemId: b.Msg.Item.Id,
	}))
	require.NoError(t, err)
	return a.Msg.Item, b.Msg.Item
}

func TestGetBacklogItem_should_ListBlockedByAndBlocking_When_DependencyExists(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)

	gotB, err := svc.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: b.Id}))
	require.NoError(t, err)
	require.Len(t, gotB.Msg.Item.BlockedBy, 1)
	assert.Equal(t, a.Id, gotB.Msg.Item.BlockedBy[0].ItemId)
	assert.Equal(t, "A blocker", gotB.Msg.Item.BlockedBy[0].Title)
	assert.NotEmpty(t, gotB.Msg.Item.BlockedBy[0].Status)

	gotA, err := svc.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: a.Id}))
	require.NoError(t, err)
	require.Len(t, gotA.Msg.Item.Blocking, 1)
	assert.Equal(t, b.Id, gotA.Msg.Item.Blocking[0].ItemId)
}

func TestGetBacklogItem_should_LeaveDependenciesEmpty_When_NoEdges(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	item, err := svc.CreateBacklogItem(t.Context(), connect.NewRequest(&sessionv1.CreateBacklogItemRequest{Title: "solo"}))
	require.NoError(t, err)

	got, err := svc.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: item.Msg.Item.Id}))
	require.NoError(t, err)
	assert.Empty(t, got.Msg.Item.BlockedBy)
	assert.Empty(t, got.Msg.Item.Blocking)
}

func TestGetBacklogItem_should_ClearBlockedBy_When_BlockerHardDeleted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)

	_, err := svc.DeleteBacklogItem(t.Context(), connect.NewRequest(&sessionv1.DeleteBacklogItemRequest{ItemId: a.Id}))
	require.NoError(t, err)

	got, err := svc.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: b.Id}))
	require.NoError(t, err)
	assert.Empty(t, got.Msg.Item.BlockedBy)
}

func TestRemoveBacklogItemDependency_should_RemoveEdgeAndBeIdempotent(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)
	req := &sessionv1.RemoveBacklogItemDependencyRequest{BlockerItemId: a.Id, BlockedItemId: b.Id}

	resp, err := svc.RemoveBacklogItemDependency(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	assert.Equal(t, b.Id, resp.Msg.Item.Id)
	assert.Empty(t, resp.Msg.Item.BlockedBy)

	// Second removal of the now-missing edge must still succeed.
	_, err = svc.RemoveBacklogItemDependency(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
}

func TestRemoveBacklogItemDependency_should_ReturnNotFound_When_ItemMissing(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, _ := newDependencyPair(t, svc)

	_, err := svc.RemoveBacklogItemDependency(t.Context(), connect.NewRequest(&sessionv1.RemoveBacklogItemDependencyRequest{
		BlockerItemId: a.Id,
		BlockedItemId: "00000000-0000-0000-0000-000000000000",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestListBacklogItemDependencies_should_ReturnBothDirections(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)

	resp, err := svc.ListBacklogItemDependencies(t.Context(), connect.NewRequest(&sessionv1.ListBacklogItemDependenciesRequest{ItemId: b.Id}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.BlockedBy, 1)
	assert.Equal(t, a.Id, resp.Msg.BlockedBy[0].ItemId)
	assert.Empty(t, resp.Msg.Blocking)

	_, err = svc.ListBacklogItemDependencies(t.Context(), connect.NewRequest(&sessionv1.ListBacklogItemDependenciesRequest{}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func listedItem(t *testing.T, svc *BacklogService, id string) *sessionv1.BacklogItem {
	t.Helper()
	resp, err := svc.ListBacklogItems(t.Context(), connect.NewRequest(&sessionv1.ListBacklogItemsRequest{}))
	require.NoError(t, err)
	for _, it := range resp.Msg.Items {
		if it.Id == id {
			return it
		}
	}
	t.Fatalf("item %s not in ListBacklogItems response", id)
	return nil
}

func TestListBacklogItems_should_ShowUnresolvedBlockerTitle_And_ClearItWhenResolved(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)

	got := listedItem(t, svc, b.Id)
	require.Len(t, got.BlockedBy, 1)
	assert.Equal(t, "A blocker", got.BlockedBy[0].Title)
	assert.Empty(t, got.Blocking, "list responses never carry the blocking direction")

	_, err := svc.ArchiveBacklogItem(t.Context(), connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: a.Id}))
	require.NoError(t, err)
	assert.Empty(t, listedItem(t, svc, b.Id).BlockedBy, "archived blocker is resolved, so the label clears")
}

func TestListBacklogItems_should_ClearBlockedBy_When_BlockerDeleted(t *testing.T) {
	t.Parallel()
	svc := newBacklogService(t)
	a, b := newDependencyPair(t, svc)
	require.Len(t, listedItem(t, svc, b.Id).BlockedBy, 1)

	_, err := svc.DeleteBacklogItem(t.Context(), connect.NewRequest(&sessionv1.DeleteBacklogItemRequest{ItemId: a.Id}))
	require.NoError(t, err)
	assert.Empty(t, listedItem(t, svc, b.Id).BlockedBy)
}

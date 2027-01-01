package backlogtools

import (
	"context"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gogitconfig "github.com/go-git/go-git/v5/config"
	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

func TestUniqueFailingTestClasses(t *testing.T) {
	// kibitzer:ignore replace-magic-literal -- realistic sample gh log lines (incl. an intentional duplicate, to assert dedup), not magic values
	log := "OutlinerRegressionTest[jvm] > testBasicOutlinerFlow[jvm] FAILED\n" +
		"OutlinerRegressionTest[jvm] > testBasicOutlinerFlow[jvm] FAILED\n" +
		"FooTest[jvm] > bar[jvm] FAILED\n" +
		"BazTest[jvm] > qux[jvm] PASSED\n"

	got := uniqueFailingTestClasses(log)

	require.Equal(t, []string{"FooTest", "OutlinerRegressionTest"}, got)
}

func TestUniqueFailingTestClasses_NoMatches(t *testing.T) {
	require.Empty(t, uniqueFailingTestClasses("BUILD FAILED\nsome unrelated gradle error\n"))
}

func TestDiffContainsClass(t *testing.T) {
	diffFiles := []string{
		"kmp/src/androidUnitTest/kotlin/dev/stapler/stelekit/ui/WikiSubdirFixDialogTest.kt",
		"kmp/src/commonMain/kotlin/dev/stapler/stelekit/ui/ScreenRouter.kt",
	}

	require.True(t, diffContainsClass(diffFiles, "WikiSubdirFixDialogTest"))
	require.False(t, diffContainsClass(diffFiles, "OutlinerRegressionTest"))
}

func TestGetBacklogStuckReport_ReturnsNotFoundError(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	handler := &backlogHandlers{storage: storage}

	req := mcptest.MakeToolReq(map[string]interface{}{
		// kibitzer:ignore replace-magic-literal -- "item_id" is the MCP tool's real argument name, matching every sibling test's mcptest.MakeToolReq call in this package
		"item_id": "00000000-0000-0000-0000-000000000999",
	})

	result, err := handler.getBacklogStuckReport(context.Background(), req)
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool))
	errObj, ok := m["error"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, mcpkit.ErrItemNotFound, errObj["code"].(string))
}

// TestGetBacklogStuckReport_RendersAcceptanceCriteriaTimelineSessionsAndNotes
// is the core regression for the diagnostic this tool ports from
// scripts/backlog-stuck-report.py: every section (AC checklist, stuck-state
// timeline including a resolved row, session history with cost, activity
// notes) must show up in one call, which is the whole point versus the
// cross-table archaeology get_backlog_item alone requires.
// kibitzer:ignore long-function -- table-setup-then-assert shape matches this file's sibling tests (e.g. TestGetBacklogItem_ReturnsItemWithEnvelope); splitting it would just move the setup into an unshared helper
func TestGetBacklogStuckReport_RendersAcceptanceCriteriaTimelineSessionsAndNotes(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:              "test: app shell coverage",
		AcceptanceCriteria: `[{"index":0,"text":"History cap boundary covered","status":"fail"}]`,
		Priority:           3,
		Status:             string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	_, err = storage.MarkStuck(ctx, item.ID, domain.StuckReasonBouncing, domain.BacklogStatusReview, "bounced 13 times in 24h")
	require.NoError(t, err)
	resolved, err := storage.ResolveStuck(ctx, item.ID, domain.StuckReasonBouncing)
	require.NoError(t, err)
	require.True(t, resolved)

	_, err = storage.MarkStuck(ctx, item.ID, domain.StuckReasonAutonomousStuck, domain.BacklogStatusReview, "stop_reason=max_turns")
	require.NoError(t, err)

	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: "11111111-1111-1111-1111-111111111111",
		SessionRole: "work",
	})
	require.NoError(t, err)

	require.NoError(t, storage.AppendActivityNote(ctx, item.ID, "", "diagnose", "Diagnostic: not an infra/product defect"))

	handler := &backlogHandlers{storage: storage}
	req := mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID})
	result, callErr := handler.getBacklogStuckReport(ctx, req)
	require.NoError(t, callErr)

	text := mcptest.ToolResultText(t, result)
	require.Contains(t, text, "--- STUCK ITEM REPORT")
	require.Contains(t, text, "## Acceptance Criteria")
	require.Contains(t, text, "History cap boundary covered")
	require.Contains(t, text, "## Stuck-state timeline (2 rows, incl. resolved)")
	require.Contains(t, text, string(domain.StuckReasonBouncing))
	require.Contains(t, text, "resolved ")
	require.Contains(t, text, string(domain.StuckReasonAutonomousStuck))
	require.Contains(t, text, "[OPEN]")
	require.Contains(t, text, "## Item sessions (1,")
	require.Contains(t, text, "role=work")
	require.Contains(t, text, "## Activity notes (1)")
	require.Contains(t, text, "Diagnostic: not an infra/product defect")
	// Not pr_pending, so no CI cross-check section.
	require.NotContains(t, text, "Live CI cross-check")
}

// TestGetBacklogStuckReport_CICrossCheck_FlagsOutOfDiffFailureAndSuggestsRerun
// is the live finding from PR tstapler/stelekit#425 turned into a regression:
// a failing check whose test file is outside the PR's diff must be flagged
// as likely pre-existing/flaky with a rerun suggestion, not silently treated
// the same as a real in-diff failure.
// kibitzer:ignore long-function -- same setup-then-assert shape as this file's other tests
func TestGetBacklogStuckReport_CICrossCheck_FlagsOutOfDiffFailureAndSuggestsRerun(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:    "test: app shell coverage",
		Priority: 3,
		Status:   string(domain.BacklogStatusPRPending),
		RepoPath: "/repo",
	})
	require.NoError(t, err)
	_, err = storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrNumber: mcptest.IntPtr(425), PrURL: mcptest.StrPtr("https://github.com/tstapler/stelekit/pull/425")}, nil)
	require.NoError(t, err)

	ref := git.CheckRunRef{RunID: "38730353308", JobID: "116420909053"}
	status, parseErr := git.ParsePRStatusPayload([]byte(`{
		"statusCheckRollup": [{
			"name": "Incremental coverage + mutation (changed files)",
			"conclusion": "FAILURE",
			"detailsUrl": "https://github.com/tstapler/stelekit/actions/runs/38730353308/job/116420909053"
		}],
		"mergeable": "MERGEABLE",
		"state": "OPEN"
	}`))
	require.NoError(t, parseErr)

	checker := &mcptest.FakeStuckReportPRChecker{
		Status: status,
		DiffFiles: []string{
			"kmp/src/androidUnitTest/kotlin/dev/stapler/stelekit/ui/WikiSubdirFixDialogTest.kt",
		},
		CheckLogs: map[git.CheckRunRef]string{
			ref: "OutlinerRegressionTest[jvm] > testBasicOutlinerFlow[jvm] FAILED\n",
		},
	}

	handler := &backlogHandlers{
		storage:          storage,
		prCheckerFactory: func(string) StuckReportPRChecker { return checker },
	}
	req := mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID})
	result, callErr := handler.getBacklogStuckReport(ctx, req)
	require.NoError(t, callErr)

	text := mcptest.ToolResultText(t, result)
	require.Contains(t, text, "## Live CI cross-check against this PR's own diff")
	require.Contains(t, text, "OutlinerRegressionTest: NOT in this PR's diff — likely pre-existing/flaky")
	require.Contains(t, text, "suggestion: `gh run rerun 38730353308 --failed --repo tstapler/stelekit` against the PR's repo")
}

func TestRerunAdvice_NamesTheRepoOnlyForAnotherRepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&gogitconfig.RemoteConfig{Name: "origin", URLs: []string{"https://github.com/o/r.git"}})
	require.NoError(t, err)

	for url, want := range map[string]string{
		"https://github.com/o/r/pull/1":     "--failed",
		"https://github.com/o/other/pull/1": "--failed --repo o/other",
	} {
		assert.Equal(t, want, rerunAdvice(&backlogdto.BacklogItemData{RepoPath: dir, PrURL: url}).flags, url)
	}
}

func TestWriteCICrossCheck_PointsGHAtThePRsRepo(t *testing.T) {
	t.Parallel()
	status, err := git.ParsePRStatusPayload([]byte(`{"statusCheckRollup":[],"mergeable":"MERGEABLE","state":"OPEN"}`))
	require.NoError(t, err)
	for url, want := range map[string]string{
		"https://github.com/tstapler/stapler-squad/pull/1785": "tstapler/stapler-squad",
		"not-a-url": "",
		"https://github.com/git@localhost:o/r/pull/1": "",
	} {
		checker := &mcptest.FakeStuckReportPRChecker{Status: status}
		h := &backlogHandlers{prCheckerFactory: func(string) StuckReportPRChecker { return checker }}
		h.writeCICrossCheck(t.Context(), &strings.Builder{}, &backlogdto.BacklogItemData{RepoPath: "/repo", PrURL: url, PrNumber: 1})
		assert.Equal(t, want, checker.GHRepo, url)
	}
}

func TestStuckReport_ShouldNameBlockingPRAndBothDetaches_WhenUnknownHoldsItem(t *testing.T) {
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "multi pr", Status: string(domain.BacklogStatusPRPending)})
	require.NoError(t, err)
	sessUUID := uuid.New().String()
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: sessUUID, SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)

	ref := func(n int) domain.PRRef {
		r, rerr := domain.NewPRRef("github.com", "acme", "app", n)
		require.NoError(t, rerr)
		return r
	}
	link := func(owner domain.PROwner, n int, st domain.PRState, at time.Time) {
		_, lerr := repo.UpsertSessionPR(ctx, owner, ref(n), domain.PRLink{
			Role: domain.PRRolePrimary, Source: domain.AttachSourceManual, AttachedAt: at,
			Initial: domain.PRInitial{State: st, Terminal: st.Terminal()},
		})
		require.NoError(t, lerr)
	}
	link(domain.ItemPROwner(item.ID), 21, domain.PRStateMerged, time.Time{})
	old := time.Now().Add(-2 * time.Hour)
	link(domain.ItemPROwner(item.ID), 23, domain.PRStateUnknown, old)
	link(domain.SessionPROwner(sessUUID), 23, domain.PRStateUnknown, old)

	run := func(on bool) string {
		h := &backlogHandlers{storage: storage, backlogReaderOverride: func() bool { return on }}
		res, callErr := h.getBacklogStuckReport(ctx, mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID}))
		require.NoError(t, callErr)
		return res.Content[0].(mcpgo.TextContent).Text
	}

	text := run(true)
	assert.Contains(t, text, "1 of 2 merged")
	assert.Contains(t, text, "Waiting on #23 (unknown)")
	assert.Contains(t, text, "detach #23 from the item")
	assert.Contains(t, text, "detach #23 from session "+sessUUID)
	assert.Contains(t, text, "Held longer than 1h0m0s")

	assert.NotContains(t, run(false), "Pull requests (", "flag off leaves the report unchanged")
}

func TestStuckReport_ShouldListBlockedCleanupWithHolder_WhenGateWithholdsWorktree(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	svc := backlogsvc.NewBacklogService(storage, nil, nil, nil, nil, nil)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{Title: "blocked cleanup", Status: string(domain.BacklogStatusDone)})
	require.NoError(t, err)
	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: "work-blocked", SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	n, url := 5, ""
	_, err = storage.UpdateBacklogItem(t.Context(), item.ID, backlogdto.BacklogItemUpdate{PrNumber: &n, PrURL: &url}, nil)
	require.NoError(t, err)
	outcome := svc.CleanupTerminalItem(t.Context(), item.ID)
	require.Equal(t, session.CleanupBlocked, outcome.Status, "pr_number=5 with no link fails closed")

	h := &backlogHandlers{storage: storage, backlogSvc: svc}
	res, err := h.getBacklogStuckReport(t.Context(), mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID}))
	require.NoError(t, err)

	text := res.Content[0].(mcpgo.TextContent).Text
	assert.Contains(t, text, "Worktree cleanup blocked")
	assert.Contains(t, text, "item "+item.ID, "the report names the holding owner")
}

// A work session with no driver is reported long before the two hour stale-work threshold.
func TestStuckReport_ShowsOrphanRow(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	ctx := context.Background()
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:              "orphaned work session",
		AcceptanceCriteria: `[]`,
		Priority:           3,
		Status:             string(domain.BacklogStatusInProgress),
	})
	require.NoError(t, err)
	work, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "22222222-2222-2222-2222-222222222222", SessionRole: "work",
	})
	require.NoError(t, err)
	require.NoError(t, storage.TouchItemSessionProgress(ctx, work.ID, time.Now().Add(-time.Hour)))

	listener := backlog.NewBacklogLifecycleListener(storage)
	listener.SetEnabled(true)
	listener.SetDriverlessProbe(func(string) (time.Time, bool) { return time.Now().Add(-51 * time.Minute), true })
	listener.ReconcileStuck(ctx)

	handler := &backlogHandlers{storage: storage}
	result, err := handler.getBacklogStuckReport(ctx, mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID}))
	require.NoError(t, err)
	text := mcptest.ToolResultText(t, result)
	require.Contains(t, text, string(domain.StuckReasonStaleWork))
	require.Contains(t, text, "[OPEN]")
}

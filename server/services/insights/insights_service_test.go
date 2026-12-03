package insights

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tokens"
	"github.com/tstapler/stapler-squad/testutil/wait"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// --------------------------------------------------------------------------
// Fake TokenStore (minimal in-memory implementation for tests)
// Implements tokens.TokenStoreReader.
// --------------------------------------------------------------------------

// Compile-time assertion: fakeTokenStore must implement TokenStoreReader.
var _ tokens.TokenStoreReader = (*svctest.FakeTokenStore)(nil)

// --------------------------------------------------------------------------
// Fake SessionStorage (in-memory list)
// --------------------------------------------------------------------------

type fakeSessionStorage struct {
	records []tokens.SessionRecord
}

func (f *fakeSessionStorage) ListSessionRecords() []tokens.SessionRecord { return f.records }

// --------------------------------------------------------------------------
// Fake insightsBacklogReader (controllable entries + optional forced error)
// --------------------------------------------------------------------------

// Compile-time assertion: fakeBacklogReader must implement insightsBacklogReader.
var _ insightsBacklogReader = (*svctest.FakeBacklogReader)(nil)

// --------------------------------------------------------------------------
// Fake insightsDeletedCostLedgerReader (Story 3 — deleted-item cost ledger)
// --------------------------------------------------------------------------

// fakeBacklogReaderWithLedger extends fakeBacklogReader with a controllable
// deleted-item cost ledger, mirroring fakeBacklogReader's controllable-entries
// shape for the second seam InsightsService optionally asserts for.
type fakeBacklogReaderWithLedger struct {
	svctest.FakeBacklogReader
	ledgerEntries []backlogdto.DeletedItemSessionCostEntry
	ledgerErr     error
	// ledgerCalls counts GetDeletedItemSessionCostLedger invocations — see
	// TestGetInsightsSummary_should_FetchBacklogEntriesAndLedgerExactlyOnce.
	ledgerCalls int
}

func (f *fakeBacklogReaderWithLedger) GetDeletedItemSessionCostLedger(_ context.Context) ([]backlogdto.DeletedItemSessionCostEntry, error) {
	f.ledgerCalls++
	if f.ledgerErr != nil {
		return nil, f.ledgerErr
	}
	return f.ledgerEntries, nil
}

// Compile-time assertions: fakeBacklogReaderWithLedger must implement both seams.
var _ insightsBacklogReader = (*fakeBacklogReaderWithLedger)(nil)
var _ insightsDeletedCostLedgerReader = (*fakeBacklogReaderWithLedger)(nil)

// --------------------------------------------------------------------------
// Helpers
// --------------------------------------------------------------------------

// newInsightsFixture returns an InsightsService wired with a fake store and
// the default pricing table. Pass nil sessionRecords to get nil associator (all orphans).
func newInsightsFixture(results []*tokens.ParseResult, sessionRecords []tokens.SessionRecord) *InsightsService {
	store := &svctest.FakeTokenStore{Results: results}
	pricing := tokens.DefaultPricingTable()
	var associator *tokens.Associator
	if sessionRecords != nil {
		storageFake := &fakeSessionStorage{records: sessionRecords}
		associator = tokens.NewAssociator(storageFake)
	}
	return NewInsightsService(store, pricing, associator, nil)
}

// Compile-time assertion: fakeSessionStorage must implement tokens.SessionStorage.
var _ tokens.SessionStorage = (*fakeSessionStorage)(nil)

// --------------------------------------------------------------------------
// TC-GO-30: GetInsightsSummary returns empty response for empty store
// --------------------------------------------------------------------------

func TestGetInsightsSummary_EmptyStore_ReturnsEmptyResponse(t *testing.T) {
	t.Parallel()
	svc := newInsightsFixture(nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	assert.Empty(t, resp.Msg.Sessions)
	assert.Equal(t, float64(0), resp.Msg.TotalCostUsd)
	assert.Equal(t, int64(0), resp.Msg.TotalInputTokens)
}

// --------------------------------------------------------------------------
// TC-GO-31: GetInsightsSummary aggregates totals correctly
// --------------------------------------------------------------------------

func TestGetInsightsSummary_AggregatesTokensAndCost(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "claude-sonnet-4", "/home/user/proj", 1000, 500, 200, now),
		svctest.NewResult("uuid-2", "claude-sonnet-4", "/home/user/proj2", 2000, 1000, 400, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	assert.Equal(t, int64(3000), resp.Msg.TotalInputTokens)
	assert.Equal(t, int64(1500), resp.Msg.TotalOutputTokens)
	assert.Equal(t, int64(600), resp.Msg.TotalCacheReadTokens)
	assert.Greater(t, resp.Msg.TotalCostUsd, float64(0))
	assert.Len(t, resp.Msg.Sessions, 2)
}

// --------------------------------------------------------------------------
// TC-GO-32: GetInsightsSummary time filter (from/to) works
// --------------------------------------------------------------------------

func TestGetInsightsSummary_TimeFilter_ExcludesOutOfRange(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	yesterday := now.Add(-24 * time.Hour)
	nextWeek := now.Add(7 * 24 * time.Hour)

	recent := svctest.NewResult("uuid-recent", "claude-sonnet-4", "/proj", 1000, 500, 0, now)
	old := svctest.NewResult("uuid-old", "claude-sonnet-4", "/proj", 999, 499, 0, yesterday.Add(-2*time.Hour))
	results := []*tokens.ParseResult{recent, old}
	svc := newInsightsFixture(results, nil)

	// Filter: from=yesterday → old entry (from 2h before yesterday) should be excluded
	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{
			From:           timestamppb.New(yesterday),
			To:             timestamppb.New(nextWeek),
			IncludeOrphans: true,
		}),
	)

	require.NoError(t, err)
	assert.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, "uuid-recent", resp.Msg.Sessions[0].ConversationId)
}

// --------------------------------------------------------------------------
// TC-GO-33: GetInsightsSummary model filter applies correctly
// --------------------------------------------------------------------------

func TestGetInsightsSummary_ModelFilter_OnlyMatchingFamily(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-sonnet", "claude-sonnet-4", "/proj", 1000, 500, 0, now),
		svctest.NewResult("uuid-opus", "claude-opus-4", "/proj2", 2000, 1000, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	filterFamily := "claude-sonnet-4"
	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{
			ModelFilter:    &filterFamily,
			IncludeOrphans: true,
		}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, "uuid-sonnet", resp.Msg.Sessions[0].ConversationId)
}

// --------------------------------------------------------------------------
// TC-GO-34: GetInsightsSummary orphan filter excludes orphans when not requested
// --------------------------------------------------------------------------

func TestGetInsightsSummary_OrphanFilter_ExcludesOrphansWhenNotRequested(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-matched", "claude-sonnet-4", "/home/user/matched", 1000, 500, 0, now),
		svctest.NewResult("uuid-orphan", "claude-sonnet-4", "/home/user/orphan", 999, 499, 0, now),
	}

	// Only one session record matches uuid-matched via path prefix
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-1", ConversationID: "uuid-matched", Path: "/home/user/matched"},
	}
	svc := newInsightsFixture(results, sessionRecords)

	// IncludeOrphans = false → only the matched session is returned
	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: false}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, "uuid-matched", resp.Msg.Sessions[0].ConversationId)
	assert.False(t, resp.Msg.Sessions[0].IsOrphan)
}

// --------------------------------------------------------------------------
// Epic 1.4 Story 1.4.1: conversation_id_filter (deep-linkable orphan lookup)
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenConversationIdFilterMatchesOrphanSession_ExpectExactlyThatSessionReturned(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-orphan", "claude-sonnet-4", "/home/user/orphan", 1000, 500, 0, now),
		svctest.NewResult("conv-other", "claude-sonnet-4", "/home/user/other", 999, 499, 0, now),
	}
	// No session records match either conversation — both are orphans, so
	// session_id_filter could never select either of them.
	svc := newInsightsFixture(results, []tokens.SessionRecord{})

	convFilter := "conv-orphan"
	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{
			ConversationIdFilter: &convFilter,
			IncludeOrphans:       true,
		}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, "conv-orphan", resp.Msg.Sessions[0].ConversationId)
	assert.True(t, resp.Msg.Sessions[0].IsOrphan)
}

func TestGetInsightsSummary_WhenSessionIdFilterSetAndNoConversationIdFilter_ExpectOnlyMatchingNonOrphanSessionReturned(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-matched", "claude-sonnet-4", "/home/user/matched", 1000, 500, 0, now),
		svctest.NewResult("uuid-other", "claude-sonnet-4", "/home/user/other", 999, 499, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-1", ConversationID: "uuid-matched", Path: "/home/user/matched"},
	}
	svc := newInsightsFixture(results, sessionRecords)

	sessionIDFilter := "sess-1"
	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{
			SessionIdFilter: &sessionIDFilter,
			IncludeOrphans:  true,
		}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, "uuid-matched", resp.Msg.Sessions[0].ConversationId)
	assert.False(t, resp.Msg.Sessions[0].IsOrphan)
}

// --------------------------------------------------------------------------
// TC-GO-35: GetInsightsSummary daily rollup bucketing
// --------------------------------------------------------------------------

func TestGetInsightsSummary_DailyRollup_BucketsPerCalendarDay(t *testing.T) {
	t.Parallel()
	loc := time.UTC
	day1 := time.Date(2026, 5, 10, 12, 0, 0, 0, loc)
	day2 := time.Date(2026, 5, 11, 12, 0, 0, 0, loc)

	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "claude-sonnet-4", "/proj", 1000, 500, 0, day1),
		svctest.NewResult("uuid-2", "claude-sonnet-4", "/proj", 800, 400, 0, day1),
		svctest.NewResult("uuid-3", "claude-sonnet-4", "/proj", 600, 300, 0, day2),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	// Should have exactly 2 daily buckets.
	require.Len(t, resp.Msg.Daily, 2)
	// Day1 bucket should have 2 sessions.
	assert.Equal(t, int32(2), resp.Msg.Daily[0].SessionCount)
	assert.Equal(t, int64(1800), resp.Msg.Daily[0].TotalInputTokens)
	// Day2 bucket should have 1 session.
	assert.Equal(t, int32(1), resp.Msg.Daily[1].SessionCount)
	assert.Equal(t, int64(600), resp.Msg.Daily[1].TotalInputTokens)
}

// --------------------------------------------------------------------------
// TC-GO-36: GetInsightsSummary model breakdown aggregation
// --------------------------------------------------------------------------

func TestGetInsightsSummary_ModelBreakdown_AggregatesPerFamily(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-s1", "claude-sonnet-4", "/proj", 1000, 500, 0, now),
		svctest.NewResult("uuid-s2", "claude-sonnet-4", "/proj", 2000, 1000, 0, now),
		svctest.NewResult("uuid-o1", "claude-opus-4", "/proj", 3000, 1500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Models, 2)

	// Find models by family name.
	modelsByFamily := make(map[string]*sessionv1.ModelBreakdown)
	for _, m := range resp.Msg.Models {
		modelsByFamily[m.ModelFamily] = m
	}

	sonnet, ok := modelsByFamily["claude-sonnet-4"]
	require.True(t, ok, "expected claude-sonnet-4 breakdown")
	assert.Equal(t, int64(3000), sonnet.TotalInputTokens)

	opus, ok := modelsByFamily["claude-opus-4"]
	require.True(t, ok, "expected claude-opus-4 breakdown")
	assert.Equal(t, int64(3000), opus.TotalInputTokens)
}

// --------------------------------------------------------------------------
// TC-GO-37: ListSessionTokens sorts by cost descending
// --------------------------------------------------------------------------

func TestListSessionTokens_SortByCostDesc(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	// opus is more expensive than sonnet.
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-cheap", "claude-haiku-3", "/proj", 100, 50, 0, now),
		svctest.NewResult("uuid-expensive", "claude-opus-4", "/proj", 5000, 2500, 0, now),
		svctest.NewResult("uuid-mid", "claude-sonnet-4", "/proj", 1000, 500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.ListSessionTokens(
		context.Background(),
		connect.NewRequest(&sessionv1.ListSessionTokensRequest{
			SortBy:   "cost",
			SortDesc: true,
		}),
	)

	require.NoError(t, err)
	require.GreaterOrEqual(t, len(resp.Msg.Sessions), 2)
	// Most expensive first.
	assert.Equal(t, "uuid-expensive", resp.Msg.Sessions[0].ConversationId)
}

// --------------------------------------------------------------------------
// TC-GO-38: ListSessionTokens pagination
// --------------------------------------------------------------------------

func TestListSessionTokens_Pagination_ReturnsCorrectPage(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := make([]*tokens.ParseResult, 5)
	for i := range results {
		results[i] = svctest.NewResult(
			"uuid-"+string(rune('A'+i)),
			"claude-sonnet-4",
			"/proj",
			int64(1000*(i+1)),
			int64(500*(i+1)),
			0,
			now.Add(-time.Duration(i)*time.Minute),
		)
	}
	svc := newInsightsFixture(results, nil)

	// First page: size 2.
	resp1, err := svc.ListSessionTokens(
		context.Background(),
		connect.NewRequest(&sessionv1.ListSessionTokensRequest{
			PageSize: 2,
		}),
	)
	require.NoError(t, err)
	assert.Len(t, resp1.Msg.Sessions, 2)
	assert.NotEmpty(t, resp1.Msg.NextPageToken)
	assert.Equal(t, int32(5), resp1.Msg.TotalCount)

	// Second page: use the token from the first page.
	resp2, err := svc.ListSessionTokens(
		context.Background(),
		connect.NewRequest(&sessionv1.ListSessionTokensRequest{
			PageSize:  2,
			PageToken: resp1.Msg.NextPageToken,
		}),
	)
	require.NoError(t, err)
	assert.Len(t, resp2.Msg.Sessions, 2)

	// Third page: last item.
	resp3, err := svc.ListSessionTokens(
		context.Background(),
		connect.NewRequest(&sessionv1.ListSessionTokensRequest{
			PageSize:  2,
			PageToken: resp2.Msg.NextPageToken,
		}),
	)
	require.NoError(t, err)
	assert.Len(t, resp3.Msg.Sessions, 1)
	assert.Empty(t, resp3.Msg.NextPageToken)
}

// --------------------------------------------------------------------------
// TC-GO-39: cache hit rate computation
// --------------------------------------------------------------------------

func TestGetInsightsSummary_CacheHitRate_ComputedCorrectly(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	// input=800, cacheRead=200  → rate = 200/(800+200) = 0.2
	results := []*tokens.ParseResult{
		{
			SessionUUID:  "uuid-cache",
			PrimaryModel: "claude-sonnet-4",
			TotalInput:   800,
			TotalOutput:  400,
			CacheRead:    200,
			FileModTime:  now,
			TurnTimeline: []tokens.TurnStats{
				{Model: "claude-sonnet-4", Input: 800, Output: 400, CacheRead: 200, Timestamp: now},
			},
			ToolUsage: map[string]tokens.ToolTokenStats{},
		},
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.InDelta(t, 0.2, resp.Msg.Sessions[0].CacheHitRate, 0.001)
	assert.InDelta(t, 0.2, resp.Msg.OverallCacheHitRate, 0.001)
}

// --------------------------------------------------------------------------
// AC-2/AC-5: unpriced-model signal reaches the RPC response
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenUnpricedModelFamily_ExpectPricingUnavailableFlagged(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "gpt-99-turbo", "/proj", 1000, 500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Models, 1)
	assert.Equal(t, "gpt-99-turbo", resp.Msg.Models[0].ModelFamily)
	assert.True(t, resp.Msg.Models[0].PricingUnavailable)
	assert.Contains(t, resp.Msg.UnpricedModels, "gpt-99-turbo")
}

// --------------------------------------------------------------------------
// AC-1: claude-sonnet-5 pricing table entry is reachable end-to-end through
// the GetInsightsSummary RPC path (not just verified in isolation by
// session/tokens/pricing_test.go).
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenSonnet5ModelUsed_ExpectNonZeroCost(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "claude-sonnet-5-20250929", "/proj", 1000, 500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Models, 1)
	assert.Equal(t, "claude-sonnet-5", resp.Msg.Models[0].ModelFamily)
	assert.False(t, resp.Msg.Models[0].PricingUnavailable)
	assert.NotContains(t, resp.Msg.UnpricedModels, "claude-sonnet-5")
	assert.Greater(t, resp.Msg.TotalCostUsd, float64(0))
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Greater(t, resp.Msg.Sessions[0].EstimatedCostUsd, float64(0))
}

func TestListSessionTokens_WhenUnpricedModelFamily_ExpectUnpricedModelsPopulated(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "gpt-99-turbo", "/proj", 1000, 500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.ListSessionTokens(
		context.Background(),
		connect.NewRequest(&sessionv1.ListSessionTokensRequest{}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, []string{"gpt-99-turbo"}, resp.Msg.Sessions[0].UnpricedModels)
}

// --------------------------------------------------------------------------
// Pre-mortem Failure #2 (P2): <synthetic> must never leak into the unpriced
// signal end-to-end, even though Epic 1.2's parser-boundary filter already
// keeps it out of TurnTimeline in production. This test constructs the
// ParseResult by hand (bypassing the parser) to prove the service layer
// itself has no separate leak path — see pre-mortem.md row 2.
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenSyntheticTurnMixedWithRealTurns_ExpectSyntheticNeverSurfacedAsUnpriced(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		{
			SessionUUID: "uuid-mixed",
			ProjectPath: "/proj",
			FileModTime: now,
			TurnTimeline: []tokens.TurnStats{
				// Synthetic turn: zero usage across every counter, matching the
				// real empirical shape Claude Code's transcript writer emits.
				{Model: "<synthetic>", Timestamp: now},
				{Model: "claude-sonnet-4", Input: 1000, Output: 500, Timestamp: now},
				{Model: "gpt-99-turbo", Input: 700, Output: 300, Timestamp: now},
			},
			TotalInput:  1700,
			TotalOutput: 800,
			ToolUsage:   map[string]tokens.ToolTokenStats{},
		},
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)

	assert.Contains(t, resp.Msg.UnpricedModels, "gpt-99-turbo")
	assert.NotContains(t, resp.Msg.UnpricedModels, "<synthetic>")

	for _, mb := range resp.Msg.Models {
		assert.NotEqual(t, "<synthetic>", mb.ModelFamily)
	}
}

// --------------------------------------------------------------------------
// AC-5: runtime signal — a newly-observed unpriced family is logged once,
// not once per request. Asserting on actual log output is awkward, so this
// asserts on the observable dedup state instead (whitebox test in package
// services): len(loggedUnpricedFamilies) stays at 1 after two calls with the
// same unpriced family.
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenCalledTwiceWithSameUnpricedFamily_ExpectLoggedOnce(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "gpt-99-turbo", "/proj", 1000, 500, 0, now),
	}
	svc := newInsightsFixture(results, nil)

	_, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)

	_, err = svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)

	assert.Len(t, svc.loggedUnpricedFamilies, 1)
	assert.True(t, svc.loggedUnpricedFamilies["gpt-99-turbo"])
}

// --------------------------------------------------------------------------
// AC-4: WatchInsights streaming test coverage, via the insightsEventSender
// seam (mirrors backlogItemEventSender/watchBacklogItems).
// --------------------------------------------------------------------------

var _ insightsEventSender = (*svctest.FakeInsightsEventSender)(nil)

// runWatchInsights launches watchInsights in a goroutine, mirroring
// runWatchBacklogItems (backlogsvc/reads/events_test.go). Cleanup/completion
// is checked via the package's existing requireCleanReturn helper.
func runWatchInsights(ctx context.Context, svc *InsightsService, sender insightsEventSender) <-chan error {
	done := make(chan error, 1)
	go func() { done <- svc.watchInsights(ctx, sender) }()
	return done
}

func TestWatchInsights_should_forwardUpdateEvent_When_TokenStoreNotifies(t *testing.T) {
	t.Parallel()
	store := tokens.NewTokenStore("")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store.Start(ctx)
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	sender := &svctest.FakeInsightsEventSender{}
	runCtx, runCancel := context.WithCancel(context.Background())
	t.Cleanup(runCancel)
	done := runWatchInsights(runCtx, svc, sender)

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 1 }, 10*time.Second, 10*time.Millisecond)

	store.OnHistoryFileChanged(validSessionFixture)
	requireUpdateEvent(t, sender.Sent)

	svctest.RequireCleanReturn(t, runCancel, done)
}

const validSessionFixture = "../../../session/tokens/testdata/valid_session.jsonl"

// requireUpdateEvent waits for the parsed fixture's "update" event. The initial
// walk's "parse_complete" can arrive before or after it, so position in the
// stream (last event, count) says nothing.
func requireUpdateEvent(t *testing.T, sent func() []*sessionv1.InsightsEvent) {
	t.Helper()
	wait.RequireEventually(t, func() bool {
		return slices.ContainsFunc(sent(), func(e *sessionv1.InsightsEvent) bool {
			return e.EventType == "update" && e.Session.GetConversationId() == "valid_session"
		})
	}, 10*time.Second, 10*time.Millisecond)
}

// firstSendHook runs onFirst inside the first Send, i.e. while watchInsights is
// still delivering its initial event.
type firstSendHook struct {
	svctest.FakeInsightsEventSender
	once    sync.Once
	onFirst func()
}

func (h *firstSendHook) Send(e *sessionv1.InsightsEvent) error {
	h.once.Do(h.onFirst)
	return h.FakeInsightsEventSender.Send(e)
}

func TestWatchInsights_should_forwardUpdateEvent_When_StoreNotifiesDuringInitialSend(t *testing.T) {
	t.Parallel()
	store := tokens.NewTokenStore("")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store.Start(ctx)
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	probe := store.Subscribe()
	t.Cleanup(func() { store.Unsubscribe(probe) })
	sender := &firstSendHook{onFirst: func() {
		store.OnHistoryFileChanged(validSessionFixture)
		timeout := time.After(10 * time.Second)
		for {
			select {
			case r := <-probe:
				if r != nil { // nil is the initial walk completing
					return
				}
			case <-timeout:
				t.Error("store never notified for the fixture")
				return
			}
		}
	}}
	runCtx, runCancel := context.WithCancel(context.Background())
	t.Cleanup(runCancel)
	done := runWatchInsights(runCtx, svc, sender)

	requireUpdateEvent(t, sender.Sent)

	svctest.RequireCleanReturn(t, runCancel, done)
}

// --------------------------------------------------------------------------
// AC-1: GetSessionTurnTimeline
// --------------------------------------------------------------------------

func TestGetSessionTurnTimeline_should_returnTurns_When_ConversationIdMatches(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-1", "claude-sonnet-4", "/proj", 1000, 500, 200, now),
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetSessionTurnTimeline(
		context.Background(),
		connect.NewRequest(&sessionv1.GetSessionTurnTimelineRequest{ConversationId: "uuid-1"}),
	)
	require.NoError(t, err)
	require.Len(t, resp.Msg.Turns, 1)
	assert.Equal(t, "claude-sonnet-4", resp.Msg.Turns[0].Model)
	assert.Equal(t, int64(1000), resp.Msg.Turns[0].InputTokens)
	assert.Equal(t, int64(500), resp.Msg.Turns[0].OutputTokens)
	assert.Equal(t, int64(200), resp.Msg.Turns[0].CacheReadTokens)
}

func TestGetSessionTurnTimeline_should_returnEmptyTurns_When_ConversationIdUnknown(t *testing.T) {
	t.Parallel()
	svc := newInsightsFixture(nil, nil)

	resp, err := svc.GetSessionTurnTimeline(
		context.Background(),
		connect.NewRequest(&sessionv1.GetSessionTurnTimelineRequest{ConversationId: "no-such-uuid"}),
	)
	require.NoError(t, err)
	assert.Empty(t, resp.Msg.Turns)
}

func TestGetSessionTurnTimeline_should_omitTimestamp_When_TurnTimestampIsZero(t *testing.T) {
	t.Parallel()
	results := []*tokens.ParseResult{
		{
			SessionUUID: "uuid-zero-ts",
			TurnTimeline: []tokens.TurnStats{
				{Model: "claude-sonnet-4", Input: 100, Output: 50}, // zero-value Timestamp
			},
			ToolUsage: map[string]tokens.ToolTokenStats{},
		},
	}
	svc := newInsightsFixture(results, nil)

	resp, err := svc.GetSessionTurnTimeline(
		context.Background(),
		connect.NewRequest(&sessionv1.GetSessionTurnTimelineRequest{ConversationId: "uuid-zero-ts"}),
	)
	require.NoError(t, err)
	require.Len(t, resp.Msg.Turns, 1)
	assert.Nil(t, resp.Msg.Turns[0].Timestamp)
}

func TestGetSessionTurnTimeline_should_returnIndependentToolNamesSlice_When_CalledTwice(t *testing.T) {
	t.Parallel()
	results := []*tokens.ParseResult{
		{
			SessionUUID: "uuid-tools",
			TurnTimeline: []tokens.TurnStats{
				{Model: "claude-sonnet-4", Input: 100, Output: 50, ToolNames: []string{"bash", "read"}},
			},
			ToolUsage: map[string]tokens.ToolTokenStats{},
		},
	}
	svc := newInsightsFixture(results, nil)
	req := connect.NewRequest(&sessionv1.GetSessionTurnTimelineRequest{ConversationId: "uuid-tools"})

	first, err := svc.GetSessionTurnTimeline(context.Background(), req)
	require.NoError(t, err)
	first.Msg.Turns[0].ToolNames[0] = "mutated"

	second, err := svc.GetSessionTurnTimeline(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, "bash", second.Msg.Turns[0].ToolNames[0], "mutating one response's ToolNames must not affect a later call's result")
}

func TestGetSessionTurnTimeline_should_returnTurns_When_backedByRealTokenStore(t *testing.T) {
	t.Parallel()
	store := tokens.NewTokenStore("")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store.Start(ctx)
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	store.OnHistoryFileChanged("../../../session/tokens/testdata/valid_session.jsonl")
	wait.RequireEventually(t, func() bool {
		return store.GetByUUID("valid_session") != nil
	}, 2*time.Second, 10*time.Millisecond)

	resp, err := svc.GetSessionTurnTimeline(
		context.Background(),
		connect.NewRequest(&sessionv1.GetSessionTurnTimelineRequest{ConversationId: "valid_session"}),
	)
	require.NoError(t, err)
	require.Len(t, resp.Msg.Turns, 3)
	// Assert the first turn's fields, not just the count — proves the real
	// parse->handler mapping (not just newResult's synthetic fixture) wires
	// model/token fields correctly. Values per testdata/valid_session.jsonl's
	// first assistant turn (parser_test.go's own documented totals).
	assert.Equal(t, int64(1000), resp.Msg.Turns[0].InputTokens)
	assert.Equal(t, int64(500), resp.Msg.Turns[0].OutputTokens)
	assert.NotEmpty(t, resp.Msg.Turns[0].Model)
}

func TestWatchInsights_should_unsubscribeAndReturn_When_ContextIsCanceled(t *testing.T) {
	t.Parallel()
	store := &subscriptionRecorder{TokenStore: tokens.NewTokenStore("")}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store.Start(ctx)
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	sender := &svctest.FakeInsightsEventSender{}
	runCtx, runCancel := context.WithCancel(context.Background())
	t.Cleanup(runCancel)
	done := runWatchInsights(runCtx, svc, sender)

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 1 }, 2*time.Second, 10*time.Millisecond)

	svctest.RequireCleanReturn(t, runCancel, done)
	// Safe to read: the watch goroutine has returned.
	require.NotNil(t, store.subscribed)
	assert.Equal(t, store.subscribed, store.unsubscribed)
}

// subscriptionRecorder records the channel watchInsights subscribes and releases.
type subscriptionRecorder struct {
	*tokens.TokenStore
	subscribed, unsubscribed <-chan *tokens.ParseResult
}

func (r *subscriptionRecorder) Subscribe() <-chan *tokens.ParseResult {
	r.subscribed = r.TokenStore.Subscribe()
	return r.subscribed
}

func (r *subscriptionRecorder) Unsubscribe(ch <-chan *tokens.ParseResult) {
	r.unsubscribed = ch
	r.TokenStore.Unsubscribe(ch)
}

// --------------------------------------------------------------------------
// Epic 1.5 Story 1.5.2: buildSessionSummary extraction parity
// --------------------------------------------------------------------------

// TestBuildSessionSummary_WhenCalledDirectly_ExpectProtoEqualToHandBuiltExpectedSummary
// exercises buildSessionSummary directly with a fixture engineered so every
// field it sets — including Epics 1.1/1.2's WasteScore, ActivityType, and
// per-tool cost fields — has a hand-derivable expected value, then asserts
// proto.Equal against a hand-built SessionTokenSummary. This is the refactor
// extraction's safety net (Task 1.5.2a/c): GetInsightsSummary and
// ListSessionTokens must produce byte-identical summaries via this one
// function.
func TestBuildSessionSummary_WhenCalledDirectly_ExpectProtoEqualToHandBuiltExpectedSummary(t *testing.T) {
	t.Parallel()

	const modelFamily = "custom-summary-model"
	pt := &tokens.PricingTable{
		Prices: map[string]tokens.ModelPricing{
			modelFamily: {
				ModelFamily:        modelFamily,
				InputPricePerMTok:  3.0,
				OutputPricePerMTok: 15.0,
				CacheWritePerMTok:  3.75,
				CacheReadPerMTok:   0.3,
			},
		},
	}

	base := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	turns := make([]tokens.TurnStats, 5)
	for i := range turns {
		turns[i] = tokens.TurnStats{
			Timestamp: base.Add(time.Duration(i) * time.Minute),
			Model:     modelFamily,
			Input:     200_000,
			Output:    100_000,
			CacheRead: 50_000,
			ToolNames: []string{"Read"},
		}
	}

	result := &tokens.ParseResult{
		SessionUUID:   "conv-abc",
		ProjectPath:   "/home/user/proj",
		PrimaryModel:  modelFamily,
		TotalInput:    1_000_000,
		TotalOutput:   500_000,
		CacheCreation: 0,
		CacheRead:     250_000,
		MessageCount:  7,
		TurnTimeline:  turns,
		ToolUsage: map[string]tokens.ToolTokenStats{
			"Read": {ToolName: "Read", CallCount: 5},
		},
		SkillActivations: []tokens.SkillActivation{
			{Name: "code-review", TurnIndex: 0, IsCommand: false},
		},
		FileModTime: base.Add(10 * time.Minute),
	}

	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-abc", ConversationID: "conv-abc", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	snapshot := associator.Snapshot()

	got, _ := buildSessionSummary(result, pt, associator, snapshot, nil)

	// Derivation (see Story 1.5.2's fixture comment above for full formulas):
	//  - EstimatedCostUsd: 1.0*3.0 + 0.5*15.0 + 0.25*0.3 = 10.575 (1M input,
	//    500K output, 250K cache-read, in units of 1M tokens).
	//  - CacheHitRate: 250,000 / (1,000,000 + 250,000) = 0.2.
	//  - Per-turn cost: 0.2*3.0 + 0.1*15.0 + 0.05*0.3 = 2.115; every turn's
	//    sole tool is "Read", so its attributed cost is 5*2.115 = 10.575,
	//    with no double-counting (one distinct tool per turn) and no
	//    unpriced turns.
	//  - ActivityType: ToolUsage is 100% "Read" (a read-tool) calls, so
	//    readRatio = 1.0 >= 0.6 -> ACTIVITY_TYPE_EXPLORATORY (the
	//    "code-review" skill name matches neither "debug" nor "refactor",
	//    so the tool-ratio fallback is what fires).
	//  - WasteScore: cacheShortfall = 0.95-0.2 = 0.75; totalTokens =
	//    1,750,000 -> ceilingPenalty = 1,750,000/2,000,000 = 0.875; first
	//    turn's context = 200,000+50,000 = 250,000 -> contextPenalty =
	//    clamp01(250,000/30,000) = 1. score = 0.75*40 + 0.875*30 + 1*30 =
	//    30 + 26.25 + 30 = 86.25.
	want := &sessionv1.SessionTokenSummary{
		SessionId:           "sess-abc",
		ConversationId:      "conv-abc",
		ProjectPath:         "/home/user/proj",
		PrimaryModel:        modelFamily,
		TotalInputTokens:    1_000_000,
		TotalOutputTokens:   500_000,
		CacheCreationTokens: 0,
		CacheReadTokens:     250_000,
		EstimatedCostUsd:    10.575,
		CacheHitRate:        0.2,
		MessageCount:        7,
		FirstMessageAt:      timestamppb.New(base),
		LastMessageAt:       timestamppb.New(base.Add(4 * time.Minute)),
		IsOrphan:            false,
		SkillActivations:    []string{"code-review"},
		TopTools: []*sessionv1.TopToolEntry{
			{
				ToolName:           "Read",
				CallCount:          5,
				CostUsd:            10.575,
				CostMayDoubleCount: false,
				CostUnpriced:       false,
			},
		},
		UnpricedModels: nil,
		WasteScore:     proto.Float64(86.25),
		ActivityType:   sessionv1.ActivityType_ACTIVITY_TYPE_EXPLORATORY,
		// CacheRoiUsd (Story 1.3.1c): cacheRead*(input-cacheRead)/1e6 -
		// cacheCreation*cacheWrite/1e6 = 250,000*(3.0-0.3)/1e6 - 0 = 0.675.
		CacheRoiUsd: 0.675,
		// SessionRole (Story 5): no backlog attribution (sessionMeta is nil) and
		// "/home/user/proj" has no /worktrees/ segment, so groupUnattributed
		// classifies it "external" rather than leaving it "".
		SessionRole: instance.SessionRoleExternal,
		// Per-category cost split (same EstimatedCostUsd formula, broken out):
		// InputCostUsd: 1.0*3.0 = 3; OutputCostUsd: 0.5*15.0 = 7.5;
		// CacheCreationCostUsd: 0 (no cache-creation tokens);
		// CacheReadCostUsd: 0.25*0.3 = 0.075.
		InputCostUsd:         3,
		OutputCostUsd:        7.5,
		CacheCreationCostUsd: 0,
		CacheReadCostUsd:     0.075,
	}

	require.Empty(t, got.UnpricedModels)
	got.UnpricedModels = nil // []string{} vs nil is not proto-meaningful; normalize before comparing.

	// EstimatedCostUsd is summed in one pass over model-family totals while
	// TopTools[0].CostUsd is summed turn-by-turn (AttributeToolCosts) — both
	// formulas are mathematically 10.575 but land on adjacent float64 values
	// (10.574999999999999 vs 10.575000000000001) due to summation order, so
	// compare the float fields with a tolerance and everything else via
	// proto.Equal on a copy with those exact fields zeroed out.
	assert.InDelta(t, 10.575, got.EstimatedCostUsd, 1e-9)
	require.Len(t, got.TopTools, 1)
	assert.InDelta(t, 10.575, got.TopTools[0].CostUsd, 1e-9)
	assert.InDelta(t, 0.675, got.CacheRoiUsd, 1e-9)
	assert.InDelta(t, 3.0, got.InputCostUsd, 1e-9)
	assert.InDelta(t, 7.5, got.OutputCostUsd, 1e-9)
	assert.InDelta(t, 0.0, got.CacheCreationCostUsd, 1e-9)
	assert.InDelta(t, 0.075, got.CacheReadCostUsd, 1e-9)

	gotForEqual := proto.Clone(got).(*sessionv1.SessionTokenSummary)
	gotForEqual.EstimatedCostUsd = 0
	gotForEqual.TopTools[0].CostUsd = 0
	gotForEqual.CacheRoiUsd = 0
	gotForEqual.InputCostUsd = 0
	gotForEqual.OutputCostUsd = 0
	gotForEqual.CacheCreationCostUsd = 0
	gotForEqual.CacheReadCostUsd = 0
	wantForEqual := proto.Clone(want).(*sessionv1.SessionTokenSummary)
	wantForEqual.EstimatedCostUsd = 0
	wantForEqual.TopTools[0].CostUsd = 0
	wantForEqual.CacheRoiUsd = 0
	wantForEqual.InputCostUsd = 0
	wantForEqual.OutputCostUsd = 0
	wantForEqual.CacheCreationCostUsd = 0
	wantForEqual.CacheReadCostUsd = 0
	assert.True(t, proto.Equal(wantForEqual, gotForEqual), "buildSessionSummary output diverged from hand-built expected summary:\n got:  %+v\n want: %+v", got, want)
}

// --------------------------------------------------------------------------
// Tags sourced from Instance.Tags through the association pipeline
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenSessionHasTags_ExpectTagsPopulated(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-tagged", "claude-sonnet-4", "/home/user/tagged", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-1", ConversationID: "uuid-tagged", Path: "/home/user/tagged", Tags: []string{"backend", "urgent"}},
	}
	svc := newInsightsFixture(results, sessionRecords)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.ElementsMatch(t, []string{"backend", "urgent"}, resp.Msg.Sessions[0].Tags)
}

func TestGetInsightsSummary_WhenSessionOrphaned_ExpectTagsEmpty(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-orphan", "claude-sonnet-4", "/home/user/orphan", 1000, 500, 0, now),
	}
	// No matching session record — orphan.
	svc := newInsightsFixture(results, []tokens.SessionRecord{})

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.True(t, resp.Msg.Sessions[0].IsOrphan)
	assert.Empty(t, resp.Msg.Sessions[0].Tags)
}

func TestBuildSessionSummary_WhenSessionHasNoTags_ExpectTagsFieldEmptySlice(t *testing.T) {
	t.Parallel()
	pt := tokens.DefaultPricingTable()
	result := &tokens.ParseResult{
		SessionUUID:  "conv-no-tags",
		ProjectPath:  "/home/user/proj",
		PrimaryModel: "claude-sonnet-4",
		TotalInput:   100,
		TotalOutput:  50,
		ToolUsage:    map[string]tokens.ToolTokenStats{},
	}
	// Matched record with a nil Tags field.
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-no-tags", ConversationID: "conv-no-tags", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	snapshot := associator.Snapshot()

	got, _ := buildSessionSummary(result, pt, associator, snapshot, nil)

	assert.False(t, got.IsOrphan)
	assert.Empty(t, got.Tags, "Tags should be empty (not causing a proto nil-vs-empty-slice issue) when the matched record has no tags")
}

// --------------------------------------------------------------------------
// Epic 1.5 Story 1.5.3: watchInsights populates InsightsEvent.Session
// --------------------------------------------------------------------------

func TestWatchInsights_WhenChannelReceivesNonNilParseResult_ExpectUpdateEventWithPopulatedSession(t *testing.T) {
	t.Parallel()
	// A test-controlled channel (rather than a real TokenStore's background
	// walk) gives deterministic control over exactly what the receive loop
	// sees — no racing a real walk's timing.
	ch := make(chan *tokens.ParseResult, 1)
	store := &svctest.FakeTokenStore{SubscribeCh: ch}
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	sender := &svctest.FakeInsightsEventSender{}
	runCtx, runCancel := context.WithCancel(context.Background())
	t.Cleanup(runCancel)
	done := runWatchInsights(runCtx, svc, sender)

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 1 }, 2*time.Second, 10*time.Millisecond)

	// notify(result) sends the non-nil *tokens.ParseResult for the reparsed
	// file (Story 1.5.1), so the "update" event built from it must carry a
	// populated Session, not the previous always-nil status quo.
	ch <- svctest.NewResult("conv-xyz", "claude-sonnet-4", "/proj", 1000, 500, 200, time.Now().UTC())

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 2 }, 2*time.Second, 10*time.Millisecond)

	last := sender.Sent()[len(sender.Sent())-1]
	assert.Equal(t, "update", last.EventType)
	require.NotNil(t, last.Session)
	assert.Equal(t, "conv-xyz", last.Session.ConversationId)

	svctest.RequireCleanReturn(t, runCancel, done)
}

func TestWatchInsights_WhenChannelReceivesNil_ExpectParseCompleteEventNotBareUpdate(t *testing.T) {
	t.Parallel()
	ch := make(chan *tokens.ParseResult, 1)
	store := &svctest.FakeTokenStore{SubscribeCh: ch}
	svc := NewInsightsService(store, tokens.DefaultPricingTable(), nil, nil)

	sender := &svctest.FakeInsightsEventSender{}
	runCtx, runCancel := context.WithCancel(context.Background())
	t.Cleanup(runCancel)
	done := runWatchInsights(runCtx, svc, sender)

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 1 }, 2*time.Second, 10*time.Millisecond)

	// notify(nil) is what a completed full-walk sends (Story 1.5.1) — this
	// must produce a real "parse_complete", not another indistinguishable
	// "update" (today's bug: the frontend's fetchSummary()-triggering branch
	// only listens for "parse_complete", so it never re-fires after the
	// first stream message).
	ch <- nil

	wait.RequireEventually(t, func() bool { return len(sender.Sent()) >= 2 }, 2*time.Second, 10*time.Millisecond)

	last := sender.Sent()[len(sender.Sent())-1]
	assert.Equal(t, "parse_complete", last.EventType)
	assert.True(t, last.AllParsed)
	assert.Nil(t, last.Session)

	svctest.RequireCleanReturn(t, runCancel, done)
}

// --------------------------------------------------------------------------
// Epic 1.1 Story 1.1.5: findings wired into GetInsightsSummary, capped+sorted
// --------------------------------------------------------------------------

// findingsFixturePricingTable builds a PricingTable with one custom model per
// session index (1..n), each priced so that detectSessionTokenCeiling fires
// with an exact DollarImpact of float64(i) — see the test's derivation
// comment below. All other prices are zero so only the output-token term
// contributes.
func findingsFixturePricingTable(n int) *tokens.PricingTable {
	prices := make(map[string]tokens.ModelPricing, n)
	for i := 1; i <= n; i++ {
		model := fmt.Sprintf("custom-model-%d", i)
		prices[model] = tokens.ModelPricing{
			ModelFamily: model,
			// 2,000,000 output tokens (2 MTok) * (i/2.0 $/MTok) = i dollars exactly
			// (division and multiplication by 2 are exact in IEEE-754 double).
			OutputPricePerMTok: float64(i) / 2.0,
		}
	}
	return &tokens.PricingTable{Prices: prices}
}

// findingsFixtureResult builds a ParseResult that trips exactly the
// detectSessionTokenCeiling detector (and no other) with DollarImpact == i:
//   - 5 turns (>= minTurnsForCacheFloor) with a 98% cache-hit rate (>= the
//     95% floor, calibrated per validation.md's Threshold Calibration step)
//     so detectCacheHitFloorBreach abstains.
//   - a single distinct model, so detectModelSwitchCacheBust abstains (needs >= 2).
//   - each turn's Input+CacheRead is 10,000 (<= the 30,000 oversized-context
//     floor), so detectOversizedStartContext abstains.
//   - total tokens (1,000 input + 2,000,000 output + 49,000 cache-read) exceed
//     the 2,000,000 session-token ceiling, so detectSessionTokenCeiling fires.
func findingsFixtureResult(i int, now time.Time) *tokens.ParseResult {
	model := fmt.Sprintf("custom-model-%d", i)
	turns := make([]tokens.TurnStats, 5)
	for t := range turns {
		turns[t] = tokens.TurnStats{
			Model:     model,
			Input:     200,
			Output:    400_000,
			CacheRead: 9_800,
			Timestamp: now,
		}
	}
	return &tokens.ParseResult{
		SessionUUID:  fmt.Sprintf("uuid-%d", i),
		PrimaryModel: model,
		Models:       []string{model},
		ProjectPath:  "/proj",
		TotalInput:   1_000,
		TotalOutput:  2_000_000,
		CacheRead:    49_000,
		FileModTime:  now,
		TurnTimeline: turns,
		ToolUsage:    map[string]tokens.ToolTokenStats{},
	}
}

func TestGetInsightsSummary_When25SessionsEachProduceOneFinding_ExpectTop20SortedByDollarImpactDesc(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	const n = 25
	results := make([]*tokens.ParseResult, 0, n)
	for i := 1; i <= n; i++ {
		results = append(results, findingsFixtureResult(i, now))
	}

	store := &svctest.FakeTokenStore{Results: results}
	pricing := findingsFixturePricingTable(n)
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Findings, 20)
	assert.Equal(t, float64(25), resp.Msg.Findings[0].DollarImpactUsd)
	assert.Equal(t, float64(6), resp.Msg.Findings[19].DollarImpactUsd)
	for i := 1; i < len(resp.Msg.Findings); i++ {
		assert.GreaterOrEqual(t, resp.Msg.Findings[i-1].DollarImpactUsd, resp.Msg.Findings[i].DollarImpactUsd)
	}
	assert.Equal(t, sessionv1.FindingType_FINDING_TYPE_SESSION_TOKEN_CEILING, resp.Msg.Findings[0].FindingType)
}

// TestGetInsightsSummary_WhenOneSessionHasDegenerateData_ExpectOtherSessionsFindingsStillReturned
// leans on Story 1.1.3c's panic-isolation inside tokens.ComputeFindings (unit-
// tested directly in findings_test.go against a panicking test double): a
// session with no turn timeline at all is the most degenerate ParseResult
// GetInsightsSummary's loop can hand to ComputeFindings, and this asserts the
// whole request still succeeds and still returns the other session's finding.
func TestGetInsightsSummary_WhenOneSessionHasDegenerateData_ExpectOtherSessionsFindingsStillReturned(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	degenerate := &tokens.ParseResult{SessionUUID: "uuid-degenerate"}
	normal := findingsFixtureResult(1, now)

	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{degenerate, normal}}
	pricing := findingsFixturePricingTable(1)
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Findings, 1)
	assert.InDelta(t, 1.0, resp.Msg.Findings[0].DollarImpactUsd, 1e-9) // per-turn summation reorders float adds
}

// --------------------------------------------------------------------------
// Epic 1.2: Per-tool/activity cost breakdown
// --------------------------------------------------------------------------

// unitCostPricingTableForServiceTests prices "unit-model" at $1,000,000/MTok
// input, so InputTokens count reads directly as USD cost — keeps fixture turn
// costs at clean, readable dollar figures across these tests.
func unitCostPricingTableForServiceTests() *tokens.PricingTable {
	return &tokens.PricingTable{
		Prices: map[string]tokens.ModelPricing{
			"unit-model": {ModelFamily: "unit-model", InputPricePerMTok: 1_000_000},
		},
	}
}

// TestGetInsightsSummary_WhenMostCalledToolUnpricedAndLessCalledToolPriced_ExpectOrderingUnchangedAndCostFieldsPopulated
// is the literal Story 1.2.2 AC example: Read (50 calls, unpriced model) must
// still sort first (call-count-desc contract unchanged), Bash (5 calls, $5.00
// attributed) gets CostUsd == 5.00, and Read gets CostUnpriced == true (never
// CostUsd == 0 masquerading as "free").
func TestGetInsightsSummary_WhenMostCalledToolUnpricedAndLessCalledToolPriced_ExpectOrderingUnchangedAndCostFieldsPopulated(t *testing.T) {
	t.Parallel()
	pricing := unitCostPricingTableForServiceTests()

	result := &tokens.ParseResult{
		SessionUUID: "uuid-tool-cost",
		TurnTimeline: []tokens.TurnStats{
			{Model: "no-such-model", Input: 1, ToolNames: []string{"Read"}},
			{Model: "unit-model", Input: 5, ToolNames: []string{"Bash"}},
		},
		ToolUsage: map[string]tokens.ToolTokenStats{
			"Read": {ToolName: "Read", CallCount: 50},
			"Bash": {ToolName: "Bash", CallCount: 5},
		},
	}

	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{result}}
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	topTools := resp.Msg.Sessions[0].TopTools
	require.Len(t, topTools, 2)

	// Call-count-desc ordering unchanged: Read (50) still sorts before Bash (5).
	assert.Equal(t, "Read", topTools[0].ToolName)
	assert.Equal(t, "Bash", topTools[1].ToolName)

	assert.True(t, topTools[0].CostUnpriced)
	assert.Equal(t, float64(0), topTools[0].CostUsd)
	assert.False(t, topTools[0].CostMayDoubleCount)

	assert.False(t, topTools[1].CostUnpriced)
	assert.Equal(t, float64(5), topTools[1].CostUsd)
	assert.False(t, topTools[1].CostMayDoubleCount)
}

func TestGetInsightsSummary_WhenMultiToolTurn_ExpectCostMayDoubleCountSetOnBothTools(t *testing.T) {
	t.Parallel()
	pricing := unitCostPricingTableForServiceTests()

	result := &tokens.ParseResult{
		SessionUUID: "uuid-double-count",
		TurnTimeline: []tokens.TurnStats{
			{Model: "unit-model", Input: 2, ToolNames: []string{"Read", "Grep"}},
		},
		ToolUsage: map[string]tokens.ToolTokenStats{
			"Read": {ToolName: "Read", CallCount: 1},
			"Grep": {ToolName: "Grep", CallCount: 1},
		},
	}

	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{result}}
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	topTools := resp.Msg.Sessions[0].TopTools
	require.Len(t, topTools, 2)
	for _, tt := range topTools {
		assert.True(t, tt.CostMayDoubleCount, "tool %s should be flagged double-counted", tt.ToolName)
		assert.Equal(t, float64(2), tt.CostUsd)
		assert.False(t, tt.CostUnpriced)
	}
}

// TestGetInsightsSummary_When3SessionsAcross2ActivityTypes_ExpectActivityBreakdownAggregatedCorrectly
// is the literal Story 1.2.4 AC example: 2 sessions classified feature_dev
// ($3.00, $4.00) and 1 classified debugging ($2.00) must aggregate into
// exactly those two ActivityCostBreakdown entries, cost-desc sorted.
func TestGetInsightsSummary_When3SessionsAcross2ActivityTypes_ExpectActivityBreakdownAggregatedCorrectly(t *testing.T) {
	t.Parallel()
	pricing := unitCostPricingTableForServiceTests()

	featureDevToolUsage := map[string]tokens.ToolTokenStats{
		"Edit": {ToolName: "Edit", CallCount: 5},
	}
	featureDevSessionA := &tokens.ParseResult{
		SessionUUID: "uuid-feature-dev-a",
		TurnTimeline: []tokens.TurnStats{
			{Model: "unit-model", Input: 3},
		},
		ToolUsage: featureDevToolUsage,
	}
	featureDevSessionB := &tokens.ParseResult{
		SessionUUID: "uuid-feature-dev-b",
		TurnTimeline: []tokens.TurnStats{
			{Model: "unit-model", Input: 4},
		},
		ToolUsage: featureDevToolUsage,
	}
	debuggingSession := &tokens.ParseResult{
		SessionUUID:      "uuid-debugging",
		SkillActivations: []tokens.SkillActivation{{Name: "code-debugging"}},
		TurnTimeline: []tokens.TurnStats{
			{Model: "unit-model", Input: 2},
		},
		ToolUsage: map[string]tokens.ToolTokenStats{},
	}

	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{featureDevSessionA, featureDevSessionB, debuggingSession}}
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.ActivityBreakdown, 2)

	// Cost-desc sorted: feature_dev ($7.00) before debugging ($2.00).
	assert.Equal(t, sessionv1.ActivityType_ACTIVITY_TYPE_FEATURE_DEV, resp.Msg.ActivityBreakdown[0].ActivityType)
	assert.Equal(t, float64(7), resp.Msg.ActivityBreakdown[0].EstimatedCostUsd)
	assert.Equal(t, int32(2), resp.Msg.ActivityBreakdown[0].SessionCount)

	assert.Equal(t, sessionv1.ActivityType_ACTIVITY_TYPE_DEBUGGING, resp.Msg.ActivityBreakdown[1].ActivityType)
	assert.Equal(t, float64(2), resp.Msg.ActivityBreakdown[1].EstimatedCostUsd)
	assert.Equal(t, int32(1), resp.Msg.ActivityBreakdown[1].SessionCount)
}

// TestGetInsightsSummary_WhenSessionClassified_ExpectActivityTypeSetOnSummary
// covers Task 1.2.3c's direct enum assignment onto SessionTokenSummary.
func TestGetInsightsSummary_WhenSessionClassified_ExpectActivityTypeSetOnSummary(t *testing.T) {
	t.Parallel()
	pricing := unitCostPricingTableForServiceTests()

	result := &tokens.ParseResult{
		SessionUUID:      "uuid-activity-type",
		SkillActivations: []tokens.SkillActivation{{Name: "code-debugging"}},
		TurnTimeline: []tokens.TurnStats{
			{Model: "unit-model", Input: 1},
		},
		ToolUsage: map[string]tokens.ToolTokenStats{},
	}

	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{result}}
	svc := NewInsightsService(store, pricing, nil, nil)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, sessionv1.ActivityType_ACTIVITY_TYPE_DEBUGGING, resp.Msg.Sessions[0].ActivityType)
}

// --------------------------------------------------------------------------
// session_role sourced from a batched GetAllItemSessionsWithBacklogInfo scan
// (ADR-029, Stories 1.3.2/1.3.3)
// --------------------------------------------------------------------------

func TestGetInsightsSummary_WhenSessionHasItemSessionRole_ExpectSessionRolePopulated(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-role", "claude-sonnet-4", "/home/user/proj", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-role", ConversationID: "uuid-role", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-role", SessionRole: instance.SessionRoleWork},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, instance.SessionRoleWork, resp.Msg.Sessions[0].SessionRole)
}

func TestGetInsightsSummary_WhenBacklogItemArchived_ExpectSessionRoleAndTagsPopulated(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-archived", "claude-sonnet-4", "/home/user/proj", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-archived", ConversationID: "uuid-archived", Path: "/home/user/proj", Tags: []string{"triage-tag"}},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-archived", SessionRole: instance.SessionRoleTriage, ItemStatus: string(domain.BacklogStatusArchived)},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, instance.SessionRoleTriage, resp.Msg.Sessions[0].SessionRole)
	assert.Equal(t, []string{"triage-tag"}, resp.Msg.Sessions[0].Tags)
}

func TestGetInsightsSummary_WhenNoItemSessionRow_ExpectSessionRoleClassifiedExternal(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-no-row", "claude-sonnet-4", "/home/user/proj", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-no-row", ConversationID: "uuid-no-row", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	// No matching entry for "sess-no-row" — simulates a session with no linked ItemSession row.
	backlogReader := &svctest.FakeBacklogReader{}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	// "/home/user/proj" has no /worktrees/ segment, so groupUnattributed
	// (Story 5) classifies it "external" rather than leaving it "".
	assert.Equal(t, instance.SessionRoleExternal, resp.Msg.Sessions[0].SessionRole)
}

func TestGetInsightsSummary_WhenBacklogReaderNil_ExpectNoPanicAndExternalRole(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("uuid-nil-reader", "claude-sonnet-4", "/home/user/proj", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-nil-reader", ConversationID: "uuid-nil-reader", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, nil)

	require.NotPanics(t, func() {
		resp, err := svc.GetInsightsSummary(
			context.Background(),
			connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
		)
		require.NoError(t, err)
		require.Len(t, resp.Msg.Sessions, 1)
		assert.Equal(t, instance.SessionRoleExternal, resp.Msg.Sessions[0].SessionRole)
	})
}

func TestSessionMetaForSessions_should_RetainItemIDAndItemTitle_When_BuildingMapFromBacklogEntries(t *testing.T) {
	t.Parallel()
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-1", SessionRole: instance.SessionRoleTriage, ItemID: "bl_abc123", ItemTitle: "Fix login bug"},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), nil, backlogReader)

	meta := svc.sessionMetaForSessions(context.Background()).meta

	require.Contains(t, meta, "sess-1")
	assert.Equal(t, SessionMeta{Role: instance.SessionRoleTriage, ItemID: "bl_abc123", ItemTitle: "Fix login bug", ItemSessionUUID: "sess-1"}, meta["sess-1"])
}

func TestSessionMetaForSessions_WhenSessionUUIDHasMultipleItemSessionEntries_ExpectFirstEntrySeenWins(t *testing.T) {
	t.Parallel()
	// Mirrors the real query's explicit Order(Desc(CreatedAt)): the newest row
	// comes first, so it must be the one the map keeps.
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "dup-uuid", SessionRole: instance.SessionRoleWork},
		{SessionUUID: "dup-uuid", SessionRole: instance.SessionRoleTriage},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), nil, backlogReader)

	meta := svc.sessionMetaForSessions(context.Background()).meta

	require.Contains(t, meta, "dup-uuid")
	assert.Equal(t, instance.SessionRoleWork, meta["dup-uuid"].Role, "must keep the first (newest) entry seen per session uuid")
}

func TestBuildSessionSummary_WhenSessionHasTagsAndRole_ExpectBothPopulated(t *testing.T) {
	t.Parallel()
	pt := tokens.DefaultPricingTable()
	result := &tokens.ParseResult{
		SessionUUID:  "conv-tags-role",
		ProjectPath:  "/home/user/proj",
		PrimaryModel: "claude-sonnet-4",
		TotalInput:   100,
		TotalOutput:  50,
		ToolUsage:    map[string]tokens.ToolTokenStats{},
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-tags-role", ConversationID: "conv-tags-role", Path: "/home/user/proj", Tags: []string{"backend"}},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	snapshot := associator.Snapshot()
	sessionMeta := map[string]SessionMeta{"sess-tags-role": {Role: instance.SessionRoleReview}}

	got, _ := buildSessionSummary(result, pt, associator, snapshot, sessionMeta)

	assert.Equal(t, []string{"backend"}, got.Tags)
	assert.Equal(t, instance.SessionRoleReview, got.SessionRole)
}

func TestBuildSessionSummary_WhenNoBacklogLinkage_ExpectSessionRoleClassifiedNotError(t *testing.T) {
	t.Parallel()
	pt := tokens.DefaultPricingTable()
	result := &tokens.ParseResult{
		SessionUUID:  "conv-no-linkage",
		ProjectPath:  "/home/user/proj",
		PrimaryModel: "claude-sonnet-4",
		TotalInput:   100,
		TotalOutput:  50,
		ToolUsage:    map[string]tokens.ToolTokenStats{},
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-no-linkage", ConversationID: "conv-no-linkage", Path: "/home/user/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	snapshot := associator.Snapshot()

	require.NotPanics(t, func() {
		got, _ := buildSessionSummary(result, pt, associator, snapshot, nil)
		// "/home/user/proj" has no /worktrees/ segment, so groupUnattributed
		// (Story 5) classifies it "external" rather than leaving it "".
		assert.Equal(t, instance.SessionRoleExternal, got.SessionRole)
	})
}

// --------------------------------------------------------------------------
// Role/item cost breakdown (Epic 4.1)
// --------------------------------------------------------------------------

// TestGetInsightsSummary_should_SumRoleBreakdownToTotalCost_When_MultipleRolesPlusUnattributedSessionPresent
// uses claude-haiku-4 (output-only tokens, $5/MTok output) so each session's
// cost is a clean, hand-checkable number: 4000/30000/280000/10000 output
// tokens -> $0.02/$0.15/$1.40/$0.05.
func TestGetInsightsSummary_should_SumRoleBreakdownToTotalCost_When_MultipleRolesPlusUnattributedSessionPresent(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-triage", "claude-haiku-4", "/proj", 0, 4000, 0, now),
		svctest.NewResult("conv-review", "claude-haiku-4", "/proj", 0, 30000, 0, now),
		svctest.NewResult("conv-work", "claude-haiku-4", "/proj", 0, 280000, 0, now),
		svctest.NewResult("conv-adhoc", "claude-haiku-4", "/proj", 0, 10000, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-triage", ConversationID: "conv-triage", Path: "/proj"},
		{SessionID: "sess-review", ConversationID: "conv-review", Path: "/proj"},
		{SessionID: "sess-work", ConversationID: "conv-work", Path: "/proj"},
		{SessionID: "sess-adhoc", ConversationID: "conv-adhoc", Path: "/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-triage", SessionRole: instance.SessionRoleTriage, ItemID: "bl_abc123", ItemTitle: "Fix login bug"},
		{SessionUUID: "sess-review", SessionRole: instance.SessionRoleReview, ItemID: "bl_abc123", ItemTitle: "Fix login bug"},
		{SessionUUID: "sess-work", SessionRole: instance.SessionRoleWork, ItemID: "bl_xyz789", ItemTitle: "Add feature"},
		// sess-adhoc has no matching entry — an ad hoc session with no backlog attribution.
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	assert.InDelta(t, 1.62, resp.Msg.TotalCostUsd, 0.0001)

	var sum float64
	for _, rb := range resp.Msg.RoleBreakdown {
		sum += rb.EstimatedCostUsd
	}
	assert.InDelta(t, resp.Msg.TotalCostUsd, sum, 0.0001, "sum(role_breakdown[].estimated_cost_usd) must equal total_cost_usd exactly")

	byRole := make(map[string]*sessionv1.RoleCostBreakdown, len(resp.Msg.RoleBreakdown))
	for _, rb := range resp.Msg.RoleBreakdown {
		byRole[rb.SessionRole] = rb
	}
	require.Contains(t, byRole, instance.SessionRoleTriage)
	assert.InDelta(t, 0.02, byRole[instance.SessionRoleTriage].EstimatedCostUsd, 0.0001)
	require.Contains(t, byRole, instance.SessionRoleReview)
	assert.InDelta(t, 0.15, byRole[instance.SessionRoleReview].EstimatedCostUsd, 0.0001)
	require.Contains(t, byRole, instance.SessionRoleWork)
	assert.InDelta(t, 1.40, byRole[instance.SessionRoleWork].EstimatedCostUsd, 0.0001)
	// sess-adhoc's project path ("/proj") isn't a stapler-squad worktree path, so
	// groupUnattributed (Story 5) buckets it under "external" rather than "" —
	// it must still bucket somewhere explicit, not be dropped.
	require.Contains(t, byRole, instance.SessionRoleExternal, "an unattributed, non-worktree session must bucket under an explicit \"external\" role, not be dropped")
	assert.InDelta(t, 0.05, byRole[instance.SessionRoleExternal].EstimatedCostUsd, 0.0001)

	require.Len(t, byRole[instance.SessionRoleTriage].Items, 1)
	assert.Equal(t, "bl_abc123", byRole[instance.SessionRoleTriage].Items[0].ItemId)
	assert.Equal(t, "Fix login bug", byRole[instance.SessionRoleTriage].Items[0].ItemTitle)
	assert.InDelta(t, 0.02, byRole[instance.SessionRoleTriage].Items[0].EstimatedCostUsd, 0.0001)
}

func TestGetInsightsSummary_RoleBreakdown_should_ExcludeUnpricedSessionFromCostSum_When_SessionSummaryReportsUnpricedModel(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-review-priced", "claude-haiku-4", "/proj", 0, 4000, 0, now),
		svctest.NewResult("conv-review-unpriced", "claude-opus-9000", "/proj", 1000, 500, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-review-priced", ConversationID: "conv-review-priced", Path: "/proj"},
		{SessionID: "sess-review-unpriced", ConversationID: "conv-review-unpriced", Path: "/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-review-priced", SessionRole: instance.SessionRoleReview, ItemID: "bl_1", ItemTitle: "Item One"},
		{SessionUUID: "sess-review-unpriced", SessionRole: instance.SessionRoleReview, ItemID: "bl_1", ItemTitle: "Item One"},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	require.Len(t, resp.Msg.RoleBreakdown, 1)
	rb := resp.Msg.RoleBreakdown[0]
	assert.Equal(t, instance.SessionRoleReview, rb.SessionRole)
	assert.InDelta(t, 0.02, rb.EstimatedCostUsd, 0.0001, "the unpriced session's $0 must not be folded in as genuinely free")
	assert.Equal(t, int32(2), rb.SessionCount)
	assert.Equal(t, int32(1), rb.UnpricedSessionCount)
	assert.InDelta(t, 0.02, resp.Msg.TotalCostUsd, 0.0001, "total_cost_usd must exclude the same subset as the role bucket")
}

func TestGetInsightsSummary_should_IncludeGeminiPricedSessionWithNoTranscript_When_ItemSessionHasNoMatchingParseResult(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-claude-triage", "claude-haiku-4", "/proj", 0, 4000, 0, now),
	}
	sessionRecords := []tokens.SessionRecord{
		{SessionID: "sess-claude-triage", ConversationID: "conv-claude-triage", Path: "/proj"},
	}
	associator := tokens.NewAssociator(&fakeSessionStorage{records: sessionRecords})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		// Has a matching Claude transcript above — must be counted once, via the
		// transcript path, not double-counted via this row's own EstimatedCostUsd.
		{SessionUUID: "sess-claude-triage", SessionRole: instance.SessionRoleTriage, ItemID: "bl_claude", ItemTitle: "Claude Item", EstimatedCostUsd: 0.02, CostPriced: true},
		// No matching transcript anywhere in results (a Gemini headless call
		// writes no JSONL) — must be folded in via Story 4.1.4's synthetic pass.
		{SessionUUID: "sess-gemini-triage", SessionRole: instance.SessionRoleTriage, ItemID: "bl_gemini", ItemTitle: "Gemini Item", EstimatedCostUsd: 0.003, CostPriced: true},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	assert.InDelta(t, 0.023, resp.Msg.TotalCostUsd, 0.0001, "claude session's transcript cost (0.02) plus the gemini fold-in (0.003), not double-counted")

	require.Len(t, resp.Msg.RoleBreakdown, 1)
	rb := resp.Msg.RoleBreakdown[0]
	assert.Equal(t, instance.SessionRoleTriage, rb.SessionRole)
	assert.InDelta(t, 0.023, rb.EstimatedCostUsd, 0.0001)
	require.Len(t, rb.Items, 2)

	byItem := make(map[string]*sessionv1.ItemRoleCost, len(rb.Items))
	for _, it := range rb.Items {
		byItem[it.ItemId] = it
	}
	require.Contains(t, byItem, "bl_gemini")
	assert.InDelta(t, 0.003, byItem["bl_gemini"].EstimatedCostUsd, 0.0001)
	assert.Equal(t, int32(1), byItem["bl_gemini"].SessionCount)
	require.Contains(t, byItem, "bl_claude")
	assert.InDelta(t, 0.02, byItem["bl_claude"].EstimatedCostUsd, 0.0001)
}

// --------------------------------------------------------------------------
// Finding dismissal (DismissFinding RPC + GetInsightsSummary filtering)
// --------------------------------------------------------------------------

// fakeDismissedFindingsStore is an in-memory DismissedFindingsRepository test
// double.
type fakeDismissedFindingsStore struct {
	mu           sync.Mutex
	dismissed    map[string]bool
	dismissCalls []domain.DismissedFindingData
}

func (f *fakeDismissedFindingsStore) DismissFinding(_ context.Context, data domain.DismissedFindingData) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dismissed == nil {
		f.dismissed = make(map[string]bool)
	}
	f.dismissed[data.FindingID] = true
	f.dismissCalls = append(f.dismissCalls, data)
	return nil
}

func (f *fakeDismissedFindingsStore) ListDismissedFindingIDs(_ context.Context) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]bool, len(f.dismissed))
	for k := range f.dismissed {
		out[k] = true
	}
	return out, nil
}

// Compile-time assertion: fakeDismissedFindingsStore must implement DismissedFindingsRepository.
var _ DismissedFindingsRepository = (*fakeDismissedFindingsStore)(nil)

func TestDismissFinding_WhenNoStoreWired_ExpectUnimplemented(t *testing.T) {
	t.Parallel()
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), nil, nil)

	_, err := svc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{FindingId: "abc"}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}

func TestDismissFinding_WhenFindingIdEmpty_ExpectInvalidArgument(t *testing.T) {
	t.Parallel()
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), nil, nil)
	svc.SetDismissedFindingsStore(&fakeDismissedFindingsStore{})

	_, err := svc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestDismissFinding_WhenPersisted_ExpectSubsequentGetInsightsSummaryExcludesIt(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	dismissedStore := &fakeDismissedFindingsStore{}
	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{findingsFixtureResult(1, now)}}
	svc := NewInsightsService(store, findingsFixturePricingTable(1), nil, nil)
	svc.SetDismissedFindingsStore(dismissedStore)

	// First call: finding present, and carries a non-empty FindingId.
	before, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	require.Len(t, before.Msg.Findings, 1)
	findingID := before.Msg.Findings[0].FindingId
	require.NotEmpty(t, findingID)

	_, err = svc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{
		FindingId:      findingID,
		SessionId:      before.Msg.Findings[0].SessionId,
		ConversationId: before.Msg.Findings[0].ConversationId,
		FindingType:    before.Msg.Findings[0].FindingType,
	}))
	require.NoError(t, err)

	after, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	assert.Empty(t, after.Msg.Findings, "dismissed finding must be excluded from subsequent GetInsightsSummary responses")
}

// A dismissal on one session/finding-type must not suppress a genuinely
// different finding (different session here; findings_test.go's
// TestComputeFindingID_WhenFindingTypeDiffers_ExpectDifferentID covers the
// different-type case at the unit level).
func TestDismissFinding_WhenOnlyOneOfTwoSessionsDismissed_ExpectOtherSessionFindingUnaffected(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	dismissedStore := &fakeDismissedFindingsStore{}
	store := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{
		findingsFixtureResult(1, now),
		findingsFixtureResult(2, now),
	}}
	svc := NewInsightsService(store, findingsFixturePricingTable(2), nil, nil)
	svc.SetDismissedFindingsStore(dismissedStore)

	before, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	require.Len(t, before.Msg.Findings, 2)

	// Dismiss only the session-1 finding.
	var dismissedID, keptConversationID string
	for _, f := range before.Msg.Findings {
		if f.ConversationId == "uuid-1" {
			dismissedID = f.FindingId
		} else {
			keptConversationID = f.ConversationId
		}
	}
	require.NotEmpty(t, dismissedID)
	_, err = svc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{FindingId: dismissedID}))
	require.NoError(t, err)

	after, err := svc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	require.Len(t, after.Msg.Findings, 1)
	assert.Equal(t, keptConversationID, after.Msg.Findings[0].ConversationId)
}

// TestDismissFinding_WhenActiveSessionConditionChangesAfterDismissal_ExpectNewFindingSurfaces
// is the acceptance-criteria case: a dismissal must survive normal
// recomputation on a FINISHED session, but must NOT silently suppress a
// materially different, later occurrence of the same (session_id,
// finding_type) pair on a STILL-ACTIVE session — because ComputeFindingID
// hashes the message text, a changed underlying condition produces a
// different finding_id and is never filtered by the old dismissal.
func TestDismissFinding_WhenActiveSessionConditionChangesAfterDismissal_ExpectNewFindingSurfaces(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	dismissedStore := &fakeDismissedFindingsStore{}
	pricing := findingsFixturePricingTable(1)

	// "Before": the session as it stood when the user dismissed the finding.
	beforeResult := findingsFixtureResult(1, now)
	beforeStore := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{beforeResult}}
	beforeSvc := NewInsightsService(beforeStore, pricing, nil, nil)
	beforeSvc.SetDismissedFindingsStore(dismissedStore)

	beforeResp, err := beforeSvc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	require.Len(t, beforeResp.Msg.Findings, 1)
	_, err = beforeSvc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{
		FindingId: beforeResp.Msg.Findings[0].FindingId,
	}))
	require.NoError(t, err)

	// "After": the same session (same SessionUUID) later grew more output
	// tokens — a still-active session's transcript mutating between calls —
	// changing the finding's dollar impact and message text.
	afterResult := findingsFixtureResult(1, now)
	afterResult.TotalOutput = 4_000_000
	for i := range afterResult.TurnTimeline {
		afterResult.TurnTimeline[i].Output = 800_000
	}
	afterStore := &svctest.FakeTokenStore{Results: []*tokens.ParseResult{afterResult}}
	afterSvc := NewInsightsService(afterStore, pricing, nil, nil)
	afterSvc.SetDismissedFindingsStore(dismissedStore)

	afterResp, err := afterSvc.GetInsightsSummary(
		context.Background(),
		connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}),
	)
	require.NoError(t, err)
	require.Len(t, afterResp.Msg.Findings, 1, "a materially changed finding on the same session must surface as new, not stay suppressed by the earlier dismissal")
	assert.NotEqual(t, beforeResp.Msg.Findings[0].FindingId, afterResp.Msg.Findings[0].FindingId)
	assert.NotEqual(t, beforeResp.Msg.Findings[0].DollarImpactUsd, afterResp.Msg.Findings[0].DollarImpactUsd)
}

// TestDismissFinding_WhenFinishedSessionRecomputedIdentically_ExpectDismissalSticks
// is the mirror case: a FINISHED session's immutable transcript recomputes
// byte-identical Findings on every call, so the same finding_id recurs and
// the dismissal must keep filtering it out indefinitely.
func TestDismissFinding_WhenFinishedSessionRecomputedIdentically_ExpectDismissalSticks(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	dismissedStore := &fakeDismissedFindingsStore{}
	pricing := findingsFixturePricingTable(1)

	svc := NewInsightsService(&svctest.FakeTokenStore{Results: []*tokens.ParseResult{findingsFixtureResult(1, now)}}, pricing, nil, nil)
	svc.SetDismissedFindingsStore(dismissedStore)

	first, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}))
	require.NoError(t, err)
	require.Len(t, first.Msg.Findings, 1)
	_, err = svc.DismissFinding(context.Background(), connect.NewRequest(&sessionv1.DismissFindingRequest{FindingId: first.Msg.Findings[0].FindingId}))
	require.NoError(t, err)

	// Re-parsed from the same (now-finished, immutable) transcript on every
	// subsequent request — a fresh ParseResult built with identical inputs,
	// exactly like a real re-parse of an unchanged JSONL file.
	svc2 := NewInsightsService(&svctest.FakeTokenStore{Results: []*tokens.ParseResult{findingsFixtureResult(1, now)}}, pricing, nil, nil)
	svc2.SetDismissedFindingsStore(dismissedStore)

	second, err := svc2.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}))
	require.NoError(t, err)
	assert.Empty(t, second.Msg.Findings, "an unchanged finished session's recomputation must keep matching the earlier dismissal")
}

// TestGetInsightsSummary_should_FetchBacklogEntriesAndLedgerExactlyOnce guards
// the fetch-once fix: GetAllItemSessionsWithBacklogInfo and
// GetDeletedItemSessionCostLedger were each queried twice per
// GetInsightsSummary call (once by sessionMetaForSessions, once again by the
// fold-in loop) before sessionMetaForSessions started returning its raw rows
// for the fold-in loop to reuse.
func TestGetInsightsSummary_should_FetchBacklogEntriesAndLedgerExactlyOnce(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	backlogReader := &fakeBacklogReaderWithLedger{
		FakeBacklogReader: svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
			{SessionUUID: "sess-once", SessionRole: instance.SessionRoleWork, ItemID: "item-1", ItemTitle: "T", EstimatedCostUsd: 1, CostPriced: true, CreatedAt: now},
		}},
		ledgerEntries: []backlogdto.DeletedItemSessionCostEntry{
			{ConversationUUID: "conv-once", SessionUUID: "sess-old-once", SessionRole: instance.SessionRoleReview,
				ItemID: "deleted-1", ItemTitle: "Deleted", EstimatedCostUsd: 0.5, CostPriced: true, CreatedAt: now},
		},
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), nil, backlogReader)

	_, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	assert.Equal(t, 1, backlogReader.Calls, "GetAllItemSessionsWithBacklogInfo must be fetched exactly once per GetInsightsSummary call")
	assert.Equal(t, 1, backlogReader.ledgerCalls, "GetDeletedItemSessionCostLedger must be fetched exactly once per GetInsightsSummary call")
}

// TestGetInsightsSummary_should_IncludeDeletedItemLedgerCost_When_NoMatchingTranscript
// (Story 3) proves a deleted item's cost ledger row is folded into
// total_cost_usd/role_breakdown when no transcript in the current token-store
// scan carries its conversation UUID — the ledger-only equivalent of Story
// 4.1.4's transcript-less ItemSession fold-in.
func TestGetInsightsSummary_should_IncludeDeletedItemLedgerCost_When_NoMatchingTranscript(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	backlogReader := &fakeBacklogReaderWithLedger{
		ledgerEntries: []backlogdto.DeletedItemSessionCostEntry{
			{ConversationUUID: "conv-deleted-1", SessionUUID: "sess-old-1", SessionRole: instance.SessionRoleReview,
				ItemID: "deleted-1", ItemTitle: "Deleted Item", EstimatedCostUsd: 0.5, CostPriced: true, CreatedAt: now},
		},
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{}, tokens.DefaultPricingTable(), tokens.NewAssociator(&fakeSessionStorage{}), backlogReader)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	assert.InDelta(t, 0.5, resp.Msg.TotalCostUsd, 0.0001)
	require.Len(t, resp.Msg.RoleBreakdown, 1)
	assert.Equal(t, instance.SessionRoleReview, resp.Msg.RoleBreakdown[0].SessionRole)
	require.Len(t, resp.Msg.RoleBreakdown[0].Items, 1)
	assert.Equal(t, "deleted-1", resp.Msg.RoleBreakdown[0].Items[0].ItemId)
	assert.Equal(t, "Deleted Item", resp.Msg.RoleBreakdown[0].Items[0].ItemTitle)
}

// TestGetInsightsSummary_WhenDeletedItemTranscriptStillOnDisk_ExpectAttributedByConversationUUIDAndNotDoubleCountedByLedger
// (Story 3) proves that when a deleted item's ledger row's conversation UUID
// still matches a transcript in the current scan (the deleted session's JSONL
// is still on disk), the transcript path attributes it via
// sessionMetaForSessions' ledger fold, and the raw-cost ledger fold-in pass
// does not additionally sum the ledger row's own EstimatedCostUsd on top.
func TestGetInsightsSummary_WhenDeletedItemTranscriptStillOnDisk_ExpectAttributedByConversationUUIDAndNotDoubleCountedByLedger(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-deleted-2", "claude-sonnet-4", "/wt/deleted", 1000, 500, 0, now),
	}
	// No live session record: the transcript is an orphan by path/UUID association.
	associator := tokens.NewAssociator(&fakeSessionStorage{})
	backlogReader := &fakeBacklogReaderWithLedger{
		ledgerEntries: []backlogdto.DeletedItemSessionCostEntry{
			{ConversationUUID: "conv-deleted-2", SessionUUID: "sess-old-2", SessionRole: instance.SessionRoleWork,
				ItemID: "deleted-2", ItemTitle: "T2", EstimatedCostUsd: 9, CostPriced: true, CreatedAt: now},
		},
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))
	require.NoError(t, err)

	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, instance.SessionRoleWork, resp.Msg.Sessions[0].SessionRole)
	require.Len(t, resp.Msg.RoleBreakdown, 1)
	assert.Equal(t, instance.SessionRoleWork, resp.Msg.RoleBreakdown[0].SessionRole)
	// The ledger row's own $9 must not be folded in on top of its transcript.
	assert.InDelta(t, resp.Msg.Sessions[0].EstimatedCostUsd, resp.Msg.TotalCostUsd, 1e-9)
}

func TestGetInsightsSummary_WhenSessionDeleted_ExpectAttributedByConversationUUIDAndNotDoubleCounted(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	results := []*tokens.ParseResult{
		svctest.NewResult("conv-gone", "claude-sonnet-4", "/wt/gone", 1000, 500, 0, now),
	}
	// No live session record: the transcript is an orphan by path/UUID association.
	associator := tokens.NewAssociator(&fakeSessionStorage{})
	backlogReader := &svctest.FakeBacklogReader{Entries: []backlogdto.ItemSessionBacklogEntry{
		{SessionUUID: "sess-gone", ConversationUUID: "conv-gone", SessionRole: instance.SessionRoleWork,
			ItemID: "item-1", ItemTitle: "T", EstimatedCostUsd: 9, CostPriced: true, CreatedAt: now},
	}}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), associator, backlogReader)

	// IncludeOrphans is false: a conversation-attributed transcript must not be filtered as an orphan.
	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.Sessions, 1)
	assert.Equal(t, instance.SessionRoleWork, resp.Msg.Sessions[0].SessionRole)
	require.Len(t, resp.Msg.RoleBreakdown, 1)
	assert.Equal(t, instance.SessionRoleWork, resp.Msg.RoleBreakdown[0].SessionRole)
	// The item session's own $9 must not be folded in on top of its transcript.
	assert.InDelta(t, resp.Msg.Sessions[0].EstimatedCostUsd, resp.Msg.TotalCostUsd, 1e-9)
}

func TestGetInsightsSummary_UnattributedRoleBreakdown_GroupsByWorktreeTitle(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	wt1 := "/home/u/.stapler-squad/workspaces/w/worktrees/steam-controls/18d2913c19117f25"
	wt2 := "/home/u/.stapler-squad/workspaces/w/worktrees/steam-controls/18d2913c19117f25/tests/e2e"
	results := []*tokens.ParseResult{
		svctest.NewResult("u1", "claude-sonnet-4", wt1, 1000, 500, 0, now),
		svctest.NewResult("u2", "claude-sonnet-4", wt2, 1000, 500, 0, now),
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), tokens.NewAssociator(&fakeSessionStorage{}), nil)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.RoleBreakdown, 1)
	unattributed := resp.Msg.RoleBreakdown[0]
	assert.Equal(t, "", unattributed.SessionRole)
	require.Len(t, unattributed.Items, 1, "one title: steam-controls (2 sessions, same worktree)")
	assert.Equal(t, "steam-controls", unattributed.Items[0].ItemTitle)
	assert.EqualValues(t, 2, unattributed.Items[0].SessionCount)
}

// TestGetInsightsSummary_UnattributedRoleBreakdown_SplitsExternalFromWorktree
// (Story 5) asserts groupUnattributed's role split: a worktree-path session
// with no backlog attribution stays in the "" (plain unattributed) bucket,
// while a non-worktree-path session with no backlog attribution — some other
// repo entirely (kibitzer here) — lands in a separate "external" bucket.
func TestGetInsightsSummary_UnattributedRoleBreakdown_SplitsExternalFromWorktree(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	worktreePath := "/home/u/.stapler-squad/workspaces/w/worktrees/steam-controls/18d2913c19117f25"
	externalPath := "/home/u/code/github/com/tstapler/kibitzer"
	results := []*tokens.ParseResult{
		svctest.NewResult("u1", "claude-sonnet-4", worktreePath, 1000, 500, 0, now),
		svctest.NewResult("u2", "claude-sonnet-4", externalPath, 1000, 500, 0, now),
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), tokens.NewAssociator(&fakeSessionStorage{}), nil)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.RoleBreakdown, 2)
	byRole := map[string]*sessionv1.RoleCostBreakdown{}
	for _, r := range resp.Msg.RoleBreakdown {
		byRole[r.SessionRole] = r
	}

	require.Contains(t, byRole, "")
	unattributed := byRole[""]
	require.Len(t, unattributed.Items, 1)
	assert.Equal(t, "steam-controls", unattributed.Items[0].ItemTitle)
	assert.EqualValues(t, 1, unattributed.Items[0].SessionCount)

	require.Contains(t, byRole, instance.SessionRoleExternal)
	external := byRole[instance.SessionRoleExternal]
	require.Len(t, external.Items, 1)
	assert.Equal(t, "kibitzer", external.Items[0].ItemTitle)
	assert.EqualValues(t, 1, external.Items[0].SessionCount)
}

// TestGetInsightsSummary_SessionRole_MatchesRoleBreakdownBucket guards the
// cross-filter bug: SessionTokenSummary.SessionRole must report the same value
// a session is actually counted under in role_breakdown (groupUnattributed's
// classification), not the raw pre-classification "" for every unattributed
// session — otherwise a UI click on the "external" bar filters SessionsTable
// by a role value no session's SessionRole ever reports, and zero rows match.
func TestGetInsightsSummary_SessionRole_MatchesRoleBreakdownBucket(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	worktreePath := "/home/u/.stapler-squad/workspaces/w/worktrees/steam-controls/18d2913c19117f25"
	externalPath := "/home/u/code/github/com/tstapler/kibitzer"
	results := []*tokens.ParseResult{
		svctest.NewResult("u1", "claude-sonnet-4", worktreePath, 1000, 500, 0, now),
		svctest.NewResult("u2", "claude-sonnet-4", externalPath, 1000, 500, 0, now),
	}
	svc := NewInsightsService(&svctest.FakeTokenStore{Results: results}, tokens.DefaultPricingTable(), tokens.NewAssociator(&fakeSessionStorage{}), nil)

	resp, err := svc.GetInsightsSummary(context.Background(), connect.NewRequest(&sessionv1.GetInsightsSummaryRequest{IncludeOrphans: true}))

	require.NoError(t, err)
	byConversation := map[string]string{}
	for _, s := range resp.Msg.Sessions {
		byConversation[s.ConversationId] = s.SessionRole
	}
	assert.Equal(t, "", byConversation["u1"], "worktree session stays in the plain unattributed bucket")
	assert.Equal(t, instance.SessionRoleExternal, byConversation["u2"], "non-worktree session must report \"external\", matching its role_breakdown bucket")
}

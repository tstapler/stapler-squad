package flow

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeExits struct {
	exits []SessionExit
	err   error
}

func (f fakeExits) Exits(context.Context, FlowWindow) ([]SessionExit, error) { return f.exits, f.err }

func exitsAgg(src ExitSource) *Aggregator {
	s := newFakeSrc().sources()
	s.Exits = src
	return NewAggregator(s, fixtureClock)
}

func TestExitsSection_CountsByRoleAndReasonWithDrillKeys(t *testing.T) {
	t.Parallel()
	agg := exitsAgg(fakeExits{exits: []SessionExit{
		{ItemID: "a", Role: "work", EndReason: "clean"},
		{ItemID: "b", Role: "work", EndReason: "clean"},
		{ItemID: "b", Role: "work", EndReason: "crash"},
		{ItemID: "c", Role: "review", EndReason: ""},
		{ItemID: "d", Role: "triage", EndReason: "parse_error"},
	}})
	q := FlowQuery{Window: WindowSpec{Days: 30}, Sections: []SectionName{SectionExits}}

	s, err := agg.Summary(context.Background(), q)
	require.NoError(t, err)
	require.Equal(t, 5, s.Exits.Total)
	require.Equal(t, 1, s.Exits.Unclassified, "a blank reason is reported as unknown")
	require.Contains(t, s.Exits.Rows, ExitBreakdownRow{Role: "work", EndReason: "clean", Count: 2, Drill: "session.end_reason.work.clean"})
	require.Contains(t, s.Exits.Rows, ExitBreakdownRow{Role: "review", EndReason: "unknown", Count: 1, Drill: "session.end_reason.review.unknown"})

	for _, row := range s.Exits.Rows {
		require.True(t, IsKnownDrillKey(row.Drill), "%s", row.Drill)
		page, err := agg.Drilldown(context.Background(), DrilldownQuery{Key: row.Drill, Query: q})
		require.NoError(t, err, row.Drill)
		require.NotZero(t, page.Items.TotalCount, row.Drill)
	}
}

func TestExitsSection_EmptyWithoutSource(t *testing.T) {
	t.Parallel()
	s, err := exitsAgg(nil).Summary(context.Background(), FlowQuery{Window: WindowSpec{Days: 30}, Sections: []SectionName{SectionExits}})
	require.NoError(t, err)
	require.Equal(t, SectionEmpty, s.Exits.Meta.Status)
}

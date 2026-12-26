package tokens

import (
	"encoding/json"
	"github.com/tstapler/stapler-squad/session/pricing"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeModelFamily_WhenDateSuffixedID_ExpectStripped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input    string
		expected string
	}{
		{"claude-sonnet-4-6-20250514", "claude-sonnet-4"},
		{"claude-sonnet-4-6", "claude-sonnet-4"},
		{"claude-opus-4-7", "claude-opus-4"},
		{"claude-3-opus-20240229", "claude-opus-3"},
		{"claude-haiku-4", "claude-haiku-4"},
		{"unknown-model-xyz", "unknown-model-xyz"},
	}

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			got := NormalizeModelFamily(c.input)
			assert.Equal(t, c.expected, got)
		})
	}
}

// TestNormalizeModelFamily_WhenGeminiSnapshotSuffix_ExpectStripped is Task
// 3.2.1b's acceptance case: a dated or numbered Gemini snapshot suffix must
// normalize to the same family as the bare model ID, mirroring the existing
// claude-* variant/date handling, without merging a distinctly-priced sibling
// (flash-lite) into gemini-2.5-flash.
func TestNormalizeModelFamily_WhenGeminiSnapshotSuffix_ExpectStripped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input    string
		expected string
	}{
		{"gemini-2.5-pro", "gemini-2.5-pro"},
		{"gemini-2.5-flash", "gemini-2.5-flash"},
		{"gemini-2.5-pro-20250619", "gemini-2.5-pro"},
		{"gemini-2.5-flash-002", "gemini-2.5-flash"},
		{"gemini-2.5-flash-lite", "gemini-2.5-flash-lite"},
		{"gemini-2.5-flash-lite-002", "gemini-2.5-flash-lite-002"},
	}

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			got := NormalizeModelFamily(c.input)
			assert.Equal(t, c.expected, got)
		})
	}
}

// TestDefaultPricingTable_WhenGeminiModel_ExpectPopulatedPricingWithSourceDate
// is Story 3.2.1's literal AC: LookupByModel("gemini-2.5-pro") must return a
// populated ModelPricing with a source-dated EffectiveDate, the same
// dated/sourced convention every other DefaultPricingTable() entry follows.
func TestDefaultPricingTable_WhenGeminiModel_ExpectPopulatedPricingWithSourceDate(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	for _, family := range []string{"gemini-2.5-pro", "gemini-2.5-flash"} {
		t.Run(family, func(t *testing.T) {
			entry, ok := pt.LookupByModel(family)
			require.True(t, ok, "expected %q entry in DefaultPricingTable()", family)
			assert.Greater(t, entry.InputPricePerMTok, 0.0)
			assert.Greater(t, entry.OutputPricePerMTok, 0.0)
			assert.Equal(t, family, entry.ModelFamily)

			_, err := time.Parse("2006-01-02", entry.EffectiveDate)
			assert.NoError(t, err, "EffectiveDate must parse as YYYY-MM-DD")
		})
	}
}

// TestEstimateCost_WhenGeminiProModel_ExpectExactPrice exercises the same
// EstimateCost path GeminiCaller's cost computation ultimately validates
// against, at $1.25/1M input + $10.00/1M output for gemini-2.5-pro.
func TestEstimateCost_WhenGeminiProModel_ExpectExactPrice(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		PrimaryModel: "gemini-2.5-pro",
		TurnTimeline: []TurnStats{
			{Model: "gemini-2.5-pro", Input: 100_000, Output: 100_000}, // under the 200k-prompt tier
		},
	}

	cost, unpriced := pt.EstimateCost(result)
	// gemini-2.5-pro: $1.25/MTok input + $10.00/MTok output = $1.125 for 100k each.
	assert.InDelta(t, 1.125, cost, 0.0001)
	assert.Empty(t, unpriced)
}

func TestEstimateCost_WhenKnownModel_ExpectExactPrice(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		PrimaryModel: "claude-sonnet-4-6",
		TotalInput:   1_000_000,
		TotalOutput:  1_000_000,
		TurnTimeline: []TurnStats{
			{Model: "claude-sonnet-4-6", Input: 1_000_000, Output: 1_000_000},
		},
	}

	cost, unpriced := pt.EstimateCost(result)
	// claude-sonnet-4: $3/MTok input + $15/MTok output = $18/MTok for 1M each
	assert.InDelta(t, 18.0, cost, 0.0001)
	assert.Empty(t, unpriced)
}

// TestEstimateCost_WhenUnknownModel_ExpectZeroCostAndFamilyFlaggedUnpriced is
// the literal AC-2/AC-5 example from requirements.md: usage present for a
// family with no PricingTable entry must be flagged unpriced, not silently
// reported as $0 indistinguishable from genuinely-free usage.
func TestEstimateCost_WhenUnknownModel_ExpectZeroCostAndFamilyFlaggedUnpriced(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		PrimaryModel: "gpt-99-turbo",
		TurnTimeline: []TurnStats{
			{Model: "gpt-99-turbo", Input: 500_000, Output: 500_000},
		},
	}

	cost, unpriced := pt.EstimateCost(result)
	assert.Equal(t, 0.0, cost)
	assert.Equal(t, []string{"gpt-99-turbo"}, unpriced)
}

func TestEstimateCost_WhenCacheReadTokens_ExpectCacheRateIncluded(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		PrimaryModel: "claude-sonnet-4",
		TurnTimeline: []TurnStats{
			{Model: "claude-sonnet-4", CacheRead: 1_000_000},
		},
	}

	cost, unpriced := pt.EstimateCost(result)
	// claude-sonnet-4 cache read rate: $0.30/MTok
	assert.InDelta(t, 0.30, cost, 0.0001)
	assert.Empty(t, unpriced)
}

func TestEstimateCost_WhenSonnet5Model_ExpectExactPrice(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		PrimaryModel: "claude-sonnet-5-20250929",
		TotalInput:   1_000_000,
		TotalOutput:  1_000_000,
		TurnTimeline: []TurnStats{
			{Model: "claude-sonnet-5-20250929", Input: 1_000_000, Output: 1_000_000},
		},
	}

	cost, unpriced := pt.EstimateCost(result)
	// claude-sonnet-5 rate: $2/MTok input +
	// $10/MTok output = $12/MTok for 1M each. Verified 2026-07-27 against
	// https://platform.claude.com/docs/en/about-claude/pricing.
	assert.InDelta(t, 12.0, cost, 0.0001)
	assert.Empty(t, unpriced)

	// Plausibility check independent of the hardcoded figure above (pre-mortem
	// Failure #1): same-generation Claude models should sit within a bounded
	// multiple of each other's rates. This catches a gross unit/order-of-magnitude
	// error (e.g. a per-1K/per-1M mix-up or transposed digit) even if that error
	// were shared by both the production table and this test's hardcoded value.
	sonnet5 := pt.Prices["claude-sonnet-5"]
	sonnet4 := pt.Prices["claude-sonnet-4"]
	require.NotZero(t, sonnet4.InputPricePerMTok)
	require.NotZero(t, sonnet4.OutputPricePerMTok)
	assert.Greater(t, sonnet5.InputPricePerMTok, sonnet4.InputPricePerMTok*0.2)
	assert.Less(t, sonnet5.InputPricePerMTok, sonnet4.InputPricePerMTok*5)
	assert.Greater(t, sonnet5.OutputPricePerMTok, sonnet4.OutputPricePerMTok*0.2)
	assert.Less(t, sonnet5.OutputPricePerMTok, sonnet4.OutputPricePerMTok*5)
}

func TestEstimateCost_WhenSonnet55Or56_ExpectOwnCacheReadRate(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	for _, model := range []string{"claude-sonnet-5-5", "claude-sonnet-5-6", "claude-sonnet-5-6-20261201"} {
		cost, unpriced := pt.EstimateCost(&ParseResult{TurnTimeline: []TurnStats{
			{Model: model, Input: 1_000_000, Output: 1_000_000, CacheCreation: 1_000_000, CacheRead: 1_000_000},
		}})
		// $2 input + $10 output + $2.50 cache write + $0.10 cache read.
		assert.InDelta(t, 14.60, cost, 0.0001, model)
		assert.Empty(t, unpriced, model)
	}
}

func TestDefaultPricingTable_WhenSonnet5EntryPresent_ExpectAllRateFieldsPopulated(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	entry, ok := pt.Prices["claude-sonnet-5"]
	require.True(t, ok, "expected claude-sonnet-5 entry in DefaultPricingTable()")

	assert.Greater(t, entry.InputPricePerMTok, 0.0)
	assert.Greater(t, entry.OutputPricePerMTok, 0.0)
	assert.Greater(t, entry.CacheWritePerMTok, 0.0)
	assert.Greater(t, entry.CacheReadPerMTok, 0.0)
	assert.Equal(t, "claude-sonnet-5", entry.ModelFamily)

	_, err := time.Parse("2006-01-02", entry.EffectiveDate)
	assert.NoError(t, err, "EffectiveDate must parse as YYYY-MM-DD")
}

// TestModelFamilyCost_WhenMixedKnownAndUnknownFamilies_ExpectKnownPricedAndUnknownFlagged
// exercises a ParseResult whose TurnTimeline has both a priced family
// (claude-sonnet-4) and an unpriced family (gpt-99-turbo) in the same
// result — the gap adversarial-review.md flagged: no prior test covered a
// mix of priced and unpriced families in one TurnTimeline.
func TestModelFamilyCost_WhenMixedKnownAndUnknownFamilies_ExpectKnownPricedAndUnknownFlagged(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	result := &ParseResult{
		TurnTimeline: []TurnStats{
			{Model: "claude-sonnet-4", Input: 1_000_000, Output: 1_000_000},
			{Model: "gpt-99-turbo", Input: 500_000, Output: 500_000},
		},
	}

	costs, unpriced := pt.ModelFamilyCost(result)

	// claude-sonnet-4: $3/MTok input + $15/MTok output = $18/MTok for 1M each.
	require.Contains(t, costs, "claude-sonnet-4")
	assert.InDelta(t, 18.0, costs["claude-sonnet-4"], 0.0001)
	assert.NotContains(t, costs, "gpt-99-turbo")

	assert.True(t, unpriced["gpt-99-turbo"])
	assert.False(t, unpriced["claude-sonnet-4"])
}

// TestEstimateCostByCategory_WhenVariedUsage_ExpectEachCategoryPricedIndependently
// covers the per-category split EstimateCost's existing tests never assert on
// directly (they only ever check the summed Total()).
func TestEstimateCostByCategory_WhenVariedUsage_ExpectEachCategoryPricedIndependently(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	t.Run("priced family with distinct per-category token counts", func(t *testing.T) {
		t.Parallel()
		result := &ParseResult{
			TurnTimeline: []TurnStats{
				{
					Model:         "claude-sonnet-4",
					Input:         1_000_000,
					Output:        1_000_000,
					CacheCreation: 1_000_000,
					CacheRead:     1_000_000,
				},
			},
		}

		costs, unpriced := pt.EstimateCostByCategory(result)

		// claude-sonnet-4 rates: $3/MTok input, $15/MTok output, $3.75/MTok
		// cache-write, $0.30/MTok cache-read (DefaultPricingTable()).
		assert.InDelta(t, 3.0, costs.Input, 0.0001)
		assert.InDelta(t, 15.0, costs.Output, 0.0001)
		assert.InDelta(t, 3.75, costs.CacheCreation, 0.0001)
		assert.InDelta(t, 0.30, costs.CacheRead, 0.0001)
		assert.Empty(t, unpriced)
	})

	t.Run("unpriced family reports zero on every category and is flagged", func(t *testing.T) {
		t.Parallel()
		result := &ParseResult{
			TurnTimeline: []TurnStats{
				{
					Model:         "gpt-99-turbo",
					Input:         500_000,
					Output:        500_000,
					CacheCreation: 500_000,
					CacheRead:     500_000,
				},
			},
		}

		costs, unpriced := pt.EstimateCostByCategory(result)

		assert.Zero(t, costs.Input)
		assert.Zero(t, costs.Output)
		assert.Zero(t, costs.CacheCreation)
		assert.Zero(t, costs.CacheRead)
		assert.Equal(t, []string{"gpt-99-turbo"}, unpriced)
	})
}

// knownActiveClaudeFamilies is maintained independently of DefaultPricingTable()'s keys —
// deliberately a second source of truth, so a maintainer must touch both this list and
// the pricing table when a new Claude model family becomes active, giving this test a
// real chance to fail loudly if one is updated without the other.
var knownActiveClaudeFamilies = []string{
	"claude-opus-4", "claude-sonnet-4", "claude-haiku-4",
	"claude-opus-3", "claude-sonnet-3", "claude-haiku-3",
	"claude-sonnet-5",
}

func TestDefaultPricingTable_WhenKnownActiveFamily_ExpectPricingEntryExists(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()
	for _, family := range knownActiveClaudeFamilies {
		_, ok := pt.Prices[family]
		assert.True(t, ok, "known active family %q has no DefaultPricingTable() entry", family)
	}
}

func TestPricingTable_WhenIsStale_Expect31DaysReturnTrue(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()
	// Override all effective dates to 31 days ago.
	oldDate := time.Now().AddDate(0, 0, -31).Format("2006-01-02")
	prices := make(map[string]ModelPricing)
	for k, v := range pt.Prices {
		v.EffectiveDate = oldDate
		prices[k] = v
	}
	pt.Prices = prices

	assert.True(t, pt.IsStale())
}

func TestPricingTable_WhenIsStale_Expect29DaysReturnFalse(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()
	// Override all effective dates to 29 days ago.
	recentDate := time.Now().UTC().AddDate(0, 0, -29).Format("2006-01-02")
	prices := make(map[string]ModelPricing)
	for k, v := range pt.Prices {
		v.EffectiveDate = recentDate
		prices[k] = v
	}
	pt.Prices = prices

	assert.False(t, pt.IsStale())
}

func TestDefaultPricingTable_WhenVerifiedAsOfDate_ExpectNoEntryAlreadyStale(t *testing.T) {
	t.Parallel()
	// Regression guard: DefaultPricingTable()'s own entries must not ship
	// already past IsStale()'s 30-day window, or the startup warning becomes
	// permanent noise instead of a signal (this bit us once — see
	// claude-opus-3/sonnet-3/haiku-3's history). Anchored to the "as of" date
	// in DefaultPricingTable's doc comment, not time.Now(): a real-time check
	// would itself become a ticking time bomb, failing on unrelated PRs the
	// moment 30 days elapse with no code change. Bump this alongside the doc
	// comment (and re-verify prices) the next time entries are refreshed.
	const asOf = "2026-07-27"
	asOfTime, err := time.Parse("2006-01-02", asOf)
	require.NoError(t, err)
	threshold := asOfTime.AddDate(0, 0, -30)

	for family, p := range DefaultPricingTable().Prices {
		if p.EffectiveDate == "" {
			continue // frozen/retired entry, intentionally exempt from staleness
		}
		d, err := time.Parse("2006-01-02", p.EffectiveDate)
		require.NoErrorf(t, err, "family %q has unparseable EffectiveDate %q", family, p.EffectiveDate)
		assert.Falsef(t, d.Before(threshold), "family %q EffectiveDate %q is already stale as of %s", family, p.EffectiveDate, asOf)
	}
}

func TestLoadPricingOverride_WhenValidConfigJSON_ExpectOverridesApplied(t *testing.T) {
	t.Parallel()
	// Write a temp override file.
	override := map[string]ModelPricing{
		"claude-sonnet-4": {
			ModelFamily:        "claude-sonnet-4",
			InputPricePerMTok:  99.0,
			OutputPricePerMTok: 199.0,
			CacheWritePerMTok:  123.75,
			CacheReadPerMTok:   9.9,
			EffectiveDate:      "2026-05-15",
		},
	}

	data, err := json.Marshal(override)
	require.NoError(t, err)

	tmpFile, err := os.CreateTemp(t.TempDir(), "pricing-*.json")
	require.NoError(t, err)
	_, err = tmpFile.Write(data)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	table, err := LoadPricingOverride(tmpFile.Name())
	require.NoError(t, err)

	// Override applied.
	assert.Equal(t, 99.0, table.Prices["claude-sonnet-4"].InputPricePerMTok)
	// Other entries retain hardcoded defaults.
	assert.Equal(t, 5.0, table.Prices["claude-opus-4"].InputPricePerMTok)
}

func TestLoadPricingOverride_WhenMalformedJSON_ExpectErrorReturnedDefaultsUntouched(t *testing.T) {
	t.Parallel()
	// Write a temp override file containing malformed JSON (trailing comma).
	malformed := []byte(`{"claude-sonnet-5": {"InputPricePerMTok": 2.00,},}`)

	tmpFile, err := os.CreateTemp(t.TempDir(), "pricing-malformed-*.json")
	require.NoError(t, err)
	_, err = tmpFile.Write(malformed)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	// A separately held defaults reference documents the caller-side contract:
	// LoadPricingOverride's error must never mutate an already-obtained
	// DefaultPricingTable() instance the caller is still holding.
	defaults := DefaultPricingTable()

	table, err := LoadPricingOverride(tmpFile.Name())

	assert.Error(t, err)
	assert.Nil(t, table)
	assert.Equal(t, 3.0, defaults.Prices["claude-sonnet-4"].InputPricePerMTok)
}

// unitCostPricingTable prices "unit-model" at $1,000,000/MTok input so that
// InputTokens count reads directly as USD cost (input/1e6 * 1e6 == input) —
// keeps fixture turn costs at clean, readable dollar figures.
func unitCostPricingTable() *PricingTable {
	return &PricingTable{
		Prices: map[string]ModelPricing{
			"unit-model": {ModelFamily: "unit-model", InputPricePerMTok: 1_000_000},
		},
	}
}

func TestEstimateTurnCost_WhenModelPriced_ExpectExactPrice(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()

	cost, priced := pt.EstimateTurnCost(TurnStats{Model: "unit-model", Input: 3})

	assert.True(t, priced)
	assert.InDelta(t, 3.0, cost, 0.0001)
}

func TestEstimateTurnCost_WhenModelUnpriced_ExpectZeroCostNotPriced(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()

	cost, priced := pt.EstimateTurnCost(TurnStats{Model: "no-such-model", Input: 3})

	assert.False(t, priced)
	assert.Equal(t, 0.0, cost)
}

// TestAttributeToolCosts_WhenMultiToolTurn_ExpectCostAddedOncePerDistinctToolAndDoubleCountedFlagSet
// is the literal Story 1.2.1 AC example: turn 1 has one tool (Read, $1.00);
// turn 2 has two Read calls plus one Grep call ($2.00) — the $2.00 must land
// on Read once (not twice, per-call) and once on Grep, and both must be
// flagged doubleCounted since they co-occurred in the same turn.
func TestAttributeToolCosts_WhenMultiToolTurn_ExpectCostAddedOncePerDistinctToolAndDoubleCountedFlagSet(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()
	r := &ParseResult{
		TurnTimeline: []TurnStats{
			{Model: "unit-model", Input: 1, ToolNames: []string{"Read"}},
			{Model: "unit-model", Input: 2, ToolNames: []string{"Read", "Read", "Grep"}},
		},
	}

	costs, doubleCounted, unpriced := AttributeToolCosts(r, pt)

	assert.InDelta(t, 3.0, costs["Read"], 0.0001)
	assert.InDelta(t, 2.0, costs["Grep"], 0.0001)
	assert.True(t, doubleCounted["Read"])
	assert.True(t, doubleCounted["Grep"])
	assert.Empty(t, unpriced)
}

func TestAttributeToolCosts_WhenSingleToolTurn_ExpectNoDoubleCountFlag(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()
	r := &ParseResult{
		TurnTimeline: []TurnStats{
			{Model: "unit-model", Input: 5, ToolNames: []string{"Read"}},
		},
	}

	costs, doubleCounted, unpriced := AttributeToolCosts(r, pt)

	assert.InDelta(t, 5.0, costs["Read"], 0.0001)
	assert.False(t, doubleCounted["Read"])
	assert.Empty(t, unpriced)
}

// TestAttributeToolCosts_WhenTurnModelUnpriced_ExpectTurnSkippedContributesZero
// is the Story 1.2.1 abstain-path AC: a turn on a model with no PricingTable
// entry must not contribute a misleading $0.00 to costs — its tools land only
// in unpriced.
func TestAttributeToolCosts_WhenTurnModelUnpriced_ExpectTurnSkippedContributesZero(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()
	r := &ParseResult{
		TurnTimeline: []TurnStats{
			{Model: "no-such-model", Input: 10, ToolNames: []string{"Bash"}},
		},
	}

	costs, doubleCounted, unpriced := AttributeToolCosts(r, pt)

	_, hasCost := costs["Bash"]
	assert.False(t, hasCost)
	assert.False(t, doubleCounted["Bash"])
	assert.True(t, unpriced["Bash"])
}

// TestAttributeToolCosts_WhenMixedPricedAndUnpricedTurns_ExpectToolInBothCostsAndUnpriced
// covers a tool with some priced turns and some unpriced turns — it must not
// be treated as "unpriced overall" by callers, since it has a real costs entry.
func TestAttributeToolCosts_WhenMixedPricedAndUnpricedTurns_ExpectToolInBothCostsAndUnpriced(t *testing.T) {
	t.Parallel()
	pt := unitCostPricingTable()
	r := &ParseResult{
		TurnTimeline: []TurnStats{
			{Model: "unit-model", Input: 4, ToolNames: []string{"Read"}},
			{Model: "no-such-model", Input: 10, ToolNames: []string{"Read"}},
		},
	}

	costs, _, unpriced := AttributeToolCosts(r, pt)

	assert.InDelta(t, 4.0, costs["Read"], 0.0001)
	assert.True(t, unpriced["Read"])
}

// TestComputeCacheROI_WhenModelUnpriced_ExpectOkFalseNotZero is Story 1.3.1's
// abstain-not-guess acceptance criterion: an unpriced session's ROI must be
// reported as undefined (ok=false), never a misleading $0.00.
func TestComputeCacheROI_WhenModelUnpriced_ExpectOkFalseNotZero(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	r := &ParseResult{
		PrimaryModel: "gpt-99-turbo",
		CacheRead:    1_000_000,
	}

	roi, ok := ComputeCacheROI(r, pt)
	assert.False(t, ok)
	assert.Equal(t, 0.0, roi)
}

// TestComputeCacheROI_WhenCacheWriteNeverReadBack_ExpectNegativeROI covers
// the case where a session paid to write a cache entry that was never read
// back — a real, expected outcome (not an error), and must sort/render as a
// signed negative dollar amount rather than being clamped to zero.
func TestComputeCacheROI_WhenCacheWriteNeverReadBack_ExpectNegativeROI(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	r := &ParseResult{
		PrimaryModel:  "claude-sonnet-4",
		CacheCreation: 1_000_000,
		CacheRead:     0,
	}

	roi, ok := ComputeCacheROI(r, pt)
	require.True(t, ok)
	// claude-sonnet-4 cache write rate: $3.75/MTok, 1M written, 0 read back.
	assert.InDelta(t, -3.75, roi, 0.0001)
}

// TestComputeCacheROI_WhenCacheReadWithoutWrite_ExpectPositiveROI is the
// happy-path counterpart: cache reads with no offsetting write cost this
// pass should show a clean net-positive savings figure.
func TestComputeCacheROI_WhenCacheReadWithoutWrite_ExpectPositiveROI(t *testing.T) {
	t.Parallel()
	pt := DefaultPricingTable()

	r := &ParseResult{
		PrimaryModel: "claude-sonnet-4",
		CacheRead:    1_000_000,
	}

	roi, ok := ComputeCacheROI(r, pt)
	require.True(t, ok)
	// claude-sonnet-4: (input $3.00 - cacheRead $0.30) * 1M/1e6 = $2.70 saved.
	assert.InDelta(t, 2.70, roi, 0.0001)
}

func TestDefaultPricingTable_PricesNonAnthropicAndHaiku5(t *testing.T) {
	pt := DefaultPricingTable()
	r := &ParseResult{
		PrimaryModel: "gpt-6.1-sol",
		TurnTimeline: []TurnStats{
			{Model: "gpt-6.1-sol", Input: 100_000, Output: 100_000, CacheRead: 100_000},
			{Model: "gpt-5.6-terra", Input: 100_000, Output: 100_000},
			{Model: "claude-haiku-5-5", Input: 20_000, Output: 20_000, CacheCreation: 20_000, CacheRead: 20_000},
		},
	}
	costs, unpriced := pt.ModelFamilyCost(r)
	assert.Empty(t, unpriced)
	assert.InDelta(t, 1.21, costs["gpt-6.1-sol"], 1e-9)
	assert.InDelta(t, 1.40, costs["gpt-5.6-terra"], 1e-9)
	assert.InDelta(t, 0.0147, costs["claude-haiku-5"], 1e-9)
}

func TestEstimateCost_AppliesLongContextTierPerTurnNotPerSession(t *testing.T) {
	pt := DefaultPricingTable()
	// Two 200k-prompt turns: each is under gpt-6.1-sol's 272k tier, though the sum is over it.
	r := &ParseResult{TurnTimeline: []TurnStats{
		{Model: "gpt-6.1-sol", Input: 200_000},
		{Model: "gpt-6.1-sol", Input: 200_000},
	}}
	cost, _ := pt.EstimateCost(r)
	assert.InDelta(t, 0.8, cost, 1e-9)

	over := &ParseResult{TurnTimeline: []TurnStats{{Model: "gpt-6.1-sol", Input: 300_000}}}
	cost, _ = pt.EstimateCost(over)
	assert.InDelta(t, 1.2, cost, 1e-9) // 300k * $4/MTok
}

func TestEstimateCost_FastSpeedMultipliesTurnCost(t *testing.T) {
	pt := DefaultPricingTable()
	r := &ParseResult{TurnTimeline: []TurnStats{{Model: "gpt-6.1-sol", Output: 100_000, Speed: pricing.SpeedFast}}}
	cost, _ := pt.EstimateCost(r)
	assert.InDelta(t, 2.0, cost, 1e-9) // 100k * $10/MTok * 2x
}

func TestNormalizeModelFamily_WhenCalledRepeatedly_ExpectSameResultFromMemo(t *testing.T) {
	t.Parallel()
	const id = "claude-sonnet-4-6-20250514"
	first := NormalizeModelFamily(id)
	assert.Equal(t, "claude-sonnet-4", first)
	assert.Equal(t, first, NormalizeModelFamily(id))
	assert.Equal(t, "", NormalizeModelFamily(""))
}

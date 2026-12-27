package tagging

import (
	"errors"
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

type fields struct {
	tags       []string
	provenance map[string]string
	suppressed map[string]bool
}

func (f *fields) state() State {
	return State{Tags: &f.tags, Provenance: &f.provenance, Suppressed: &f.suppressed}
}

func TestFilterSuppressed_should_DropOnlySuppressedCandidates_When_MixedCandidateListGiven(t *testing.T) {
	t.Parallel()
	candidates := []string{"Bugfix", "Feature", "Urgent"}
	suppressed := map[string]bool{"Feature": true}

	got := FilterSuppressed(candidates, suppressed)

	want := []string{"Bugfix", "Urgent"}
	if len(got) != len(want) {
		t.Fatalf("FilterSuppressed(%v, %v) = %v, want %v", candidates, suppressed, got, want)
	}
	for idx, tag := range want {
		if got[idx] != tag {
			t.Fatalf("FilterSuppressed(%v, %v) = %v, want %v", candidates, suppressed, got, want)
		}
	}
}

func TestApplyMatches_should_SkipReservedAndSuppressedTags_And_RecordTheMatchingRule(t *testing.T) {
	t.Parallel()
	f := &fields{suppressed: map[string]bool{"Muted": true}}

	f.state().ApplyMatches([]classifier.TagMatch{
		{Tag: TagBacklogWork, RuleID: "r1"},
		{Tag: "Muted", RuleID: "r2"},
		{Tag: "Hotfix", RuleID: "r3"},
	})

	assert.Equal(t, []string{"Hotfix"}, f.tags)
	assert.Equal(t, map[string]string{"Hotfix": "r3"}, f.provenance)
}

func TestRetractStale_should_DropARuleOwnedTagOnlyWhenItsRuleNoLongerHolds(t *testing.T) {
	t.Parallel()
	f := &fields{
		tags:       []string{"Keep", "Stale", "Orphan", "FromLLM", "Mine"},
		provenance: map[string]string{"Keep": "holds", "Stale": "fails", "Orphan": "deleted", "FromLLM": LlmSentinelRuleID},
	}
	rules := []classifier.TaggingRule{
		{RuleMeta: classifier.RuleMeta{ID: "holds", Enabled: true}, NamePattern: regexp.MustCompile("^s")},
		{RuleMeta: classifier.RuleMeta{ID: "fails", Enabled: true}, NamePattern: regexp.MustCompile("^x")},
	}

	f.state().RetractStale(rules, classifier.SessionTaggingContext{Name: "sess"}, "sess")

	assert.Equal(t, []string{"Keep", "FromLLM", "Mine"}, f.tags, "a failing and a deleted rule retract; LLM and user tags stay")
	assert.Equal(t, map[string]string{"Keep": "holds", "FromLLM": LlmSentinelRuleID}, f.provenance)
}

func TestRetractStale_should_RetractATag_When_ItsOwningRuleIsDisabled(t *testing.T) {
	t.Parallel()
	f := &fields{
		tags:       []string{"Off"},
		provenance: map[string]string{"Off": "disabled"},
	}
	rules := []classifier.TaggingRule{{RuleMeta: classifier.RuleMeta{ID: "disabled", Enabled: false}}}

	f.state().RetractStale(rules, classifier.SessionTaggingContext{Name: "sess"}, "sess")

	assert.Empty(t, f.tags)
	assert.Empty(t, f.provenance)
}

func TestDropUnclassified_should_RemoveItOnlyAlongsideAnotherTag(t *testing.T) {
	t.Parallel()
	alone := &fields{tags: []string{UnclassifiedTag}, provenance: map[string]string{UnclassifiedTag: LlmSentinelRuleID}}
	alone.state().DropUnclassified()
	assert.Equal(t, []string{UnclassifiedTag}, alone.tags)

	both := &fields{tags: []string{UnclassifiedTag, "Real"}, provenance: map[string]string{UnclassifiedTag: LlmSentinelRuleID}}
	both.state().DropUnclassified()
	assert.Equal(t, []string{"Real"}, both.tags)
	assert.NotContains(t, both.provenance, UnclassifiedTag)
}

func TestSuppressIfProvenanced_should_SuppressOnlyProvenancedTags_NeverUnclassified(t *testing.T) {
	t.Parallel()
	f := &fields{provenance: map[string]string{"Rule": "r1", UnclassifiedTag: LlmSentinelRuleID}}
	s := f.state()

	s.SuppressIfProvenanced("Plain")
	assert.Empty(t, f.suppressed, "a plain user tag has nothing to suppress")
	s.SuppressIfProvenanced(UnclassifiedTag)
	assert.Empty(t, f.suppressed, "Unclassified is never suppressible")
	assert.NotContains(t, f.provenance, UnclassifiedTag)
	s.SuppressIfProvenanced("Rule")
	assert.Equal(t, map[string]bool{"Rule": true}, f.suppressed)
	assert.NotContains(t, f.provenance, "Rule")

	s.ClearSuppression("Rule")
	assert.Empty(t, f.suppressed)
}

func TestReplace_should_SuppressRemovedRuleTagsAndClearReAddedOnes(t *testing.T) {
	t.Parallel()
	f := &fields{
		tags:       []string{"RuleTag", "Plain"},
		provenance: map[string]string{"RuleTag": "r1"},
		suppressed: map[string]bool{"Back": true},
	}
	m := NewManager(&f.tags)

	require.NoError(t, f.state().Replace(&m, []string{"Plain", "Back"}))

	assert.Equal(t, []string{"Plain", "Back"}, f.tags)
	assert.Equal(t, map[string]bool{"RuleTag": true}, f.suppressed, "RuleTag removed and suppressed; Back re-added and cleared")

	tooLong := string(make([]byte, MaxTagLength+1))
	err := f.state().Replace(&m, []string{tooLong})
	var long ErrTagTooLong
	require.True(t, errors.As(err, &long))
	assert.Equal(t, []string{"Plain", "Back"}, f.tags, "a failed replace changes nothing")
}

func TestApplyLLMResult_should_ReplaceItsOwnTagsAndLeaveOthers(t *testing.T) {
	t.Parallel()
	f := &fields{
		tags:       []string{"Frontend", "Manual"},
		provenance: map[string]string{"Frontend": LlmSentinelRuleID, "Manual": "some-rule"},
		suppressed: map[string]bool{"Muted": true},
	}

	f.state().ApplyLLMResult([]string{"Backend", "Muted", TagBacklogReview}, LlmSentinelRuleID)

	assert.True(t, slices.Equal(f.tags, []string{"Manual", "Backend"}), "got %v", f.tags)
	assert.Equal(t, map[string]string{"Manual": "some-rule", "Backend": LlmSentinelRuleID}, f.provenance)
}

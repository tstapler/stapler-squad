package headless

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// Each feature key is shared by every item and session, so a second call must
// not resume the conversation the first one started.
func TestFeatures_should_NotResumeAnotherCallsConversation_When_CalledTwice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	callers := map[string]struct {
		reply string
		call  func(PoolClient)
	}{
		"summarize item":      {`{}`, func(p PoolClient) { _, _ = SummarizeBacklogItem(ctx, p, "t", "d") }},
		"acceptance criteria": {`[\"a\"]`, func(p PoolClient) { _, _ = GenerateAcceptanceCriteria(ctx, p, "t", "d") }},
		"PR description":      {`body`, func(p PoolClient) { _, _ = DraftPRDescription(ctx, p, "t", "d", "diff", "b", DiscardCost) }},
		"commit message":      {`msg`, func(p PoolClient) { _, _ = SuggestCommitMessage(ctx, p, "diff") }},
		"completion summary":  {`text`, func(p PoolClient) { _, _, _ = GenerateSessionCompletionNarrative(ctx, p, "t", "g", "diff", "") }},
		"handoff summary":     {`text`, func(p PoolClient) { _, _ = GenerateHandoffSummary(ctx, p, "t", nil, nil, nil) }},
		"session tags":        {`{}`, func(p PoolClient) { GenerateSessionTags(ctx, p, classifier.SessionTaggingContext{}, nil) }},
		"session tags batch": {`{}`, func(p PoolClient) {
			GenerateSessionTagsBatch(ctx, p, []classifier.SessionTaggingContext{{Name: "n"}}, nil, nil)
		}},
	}
	for name, c := range callers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result := `{"type":"result","session_id":"earlier","result":"` + c.reply + `"}`
			runner := NewFakeRunner(result, result)
			pool := NewPoolWithRunner(PoolConfig{}, runner)

			c.call(pool)
			c.call(pool)

			require.Equal(t, 2, runner.CallCount())
			assert.NotContains(t, runner.ArgsForCall(1), "--resume")
		})
	}
}

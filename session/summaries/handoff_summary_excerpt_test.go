package summaries

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/claudeproc"
)

func makeTestMessages(n int) []claudeproc.ClaudeConversationMessage {
	msgs := make([]claudeproc.ClaudeConversationMessage, n)
	for i := 0; i < n; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs[i] = claudeproc.ClaudeConversationMessage{
			Role:    role,
			Content: strings.Repeat("x", 10) + "-msg-" + string(rune('0'+i)),
		}
	}
	return msgs
}

func TestBuildTranscriptWindow_SplitsHeadMiddleTailForLongConversation(t *testing.T) {
	messages := makeTestMessages(10)

	window := buildTranscriptWindow(messages)

	require.Len(t, window.Head, 2)
	require.Len(t, window.Middle, 6)
	require.Len(t, window.Tail, 2)

	assert.Equal(t, messages[0:2], window.Head)
	assert.Equal(t, messages[2:8], window.Middle)
	assert.Equal(t, messages[8:10], window.Tail)
}

func TestBuildTranscriptWindow_ShortConversationHasEmptyMiddle(t *testing.T) {
	messages := makeTestMessages(4)

	window := buildTranscriptWindow(messages)

	assert.Equal(t, messages[0:2], window.Head)
	assert.Empty(t, window.Middle)
	assert.Equal(t, messages[2:4], window.Tail)
}

func TestPruneExcerptText_TruncatesOversizedContentWithMarker(t *testing.T) {
	content := strings.Repeat("a", 20000)

	result := pruneExcerptText(content)

	require.True(t, strings.HasSuffix(result, "... [truncated]"))
	assert.Equal(t, maxExcerptMessageBytes+len("... [truncated]"), len(result))
	assert.Equal(t, content[:maxExcerptMessageBytes], result[:maxExcerptMessageBytes])
}

func TestPruneExcerptText_LeavesContentUnchanged_When_UnderByteCap(t *testing.T) {
	content := strings.Repeat("a", 100)

	result := pruneExcerptText(content)

	assert.Equal(t, content, result)
}

// buildBudgetTestMiddle returns 15 messages of exactly maxExcerptMessageBytes
// bytes each (60000 total) so pruneExcerptText leaves each message's content
// unchanged (it truncates only when strictly over the cap), isolating the
// applySummaryBudget drop behavior from single-message truncation.
func buildBudgetTestMiddle() []claudeproc.ClaudeConversationMessage {
	middle := make([]claudeproc.ClaudeConversationMessage, 15)
	for i := range middle {
		middle[i] = claudeproc.ClaudeConversationMessage{
			Role:    "user",
			Content: strings.Repeat("m", maxExcerptMessageBytes),
		}
	}
	return middle
}

func TestApplySummaryBudget_CapsAtByteBudgetWithoutSplittingAMessage(t *testing.T) {
	middle := buildBudgetTestMiddle()
	require.Equal(t, 60000, totalContentLen(middle))

	budget := SummaryBudget{MiddleExcerptMaxBytes: 48000}
	result := applySummaryBudget(middle, budget)

	assert.LessOrEqual(t, totalContentLen(result), budget.MiddleExcerptMaxBytes)
	for _, msg := range result {
		assert.Equal(t, maxExcerptMessageBytes, len(msg.Content), "message content should never be split mid-content")
	}
}

func totalContentLen(msgs []claudeproc.ClaudeConversationMessage) int {
	total := 0
	for _, msg := range msgs {
		total += len(msg.Content)
	}
	return total
}

func TestApplySummaryBudget_DropsOldestMiddleMessagesFirst(t *testing.T) {
	middle := buildBudgetTestMiddle()

	budget := SummaryBudget{MiddleExcerptMaxBytes: 48000}
	result := applySummaryBudget(middle, budget)

	// Retained messages must be a suffix of the original middle slice.
	require.LessOrEqual(t, len(result), len(middle))
	suffixStart := len(middle) - len(result)
	for i, msg := range result {
		assert.Equal(t, middle[suffixStart+i].Content, msg.Content)
	}
}

// TestPruneMessages_TruncatesOversizedMessageContent_PreservingMessageCount
// covers the fix for Head/Tail bypassing the byte cap: pruneMessages must
// truncate any individual oversized message's content (matching
// pruneExcerptText's behavior) while never dropping a message -- Head/Tail
// must stay verbatim in count.
func TestPruneMessages_TruncatesOversizedMessageContent_PreservingMessageCount(t *testing.T) {
	messages := []claudeproc.ClaudeConversationMessage{
		{Role: "user", Content: strings.Repeat("a", 100)},
		{Role: "assistant", Content: strings.Repeat("b", 20000)},
	}

	result := pruneMessages(messages)

	require.Len(t, result, 2)
	assert.Equal(t, messages[0].Content, result[0].Content, "under-cap content must be unchanged")
	assert.True(t, strings.HasSuffix(result[1].Content, "... [truncated]"))
	assert.Equal(t, maxExcerptMessageBytes+len("... [truncated]"), len(result[1].Content))
}

// TestNewSummaryBudget_ClampsAtCeilingForVeryLargeTranscript verifies the
// ceiling behavior required by requirements.md/plan.md: a very long
// conversation's excerpt budget never exceeds MaxMiddleExcerptTokens*4 bytes,
// even though the proportional (totalTranscriptBytes/2) term would otherwise
// be far larger.
func TestNewSummaryBudget_ClampsAtCeilingForVeryLargeTranscript(t *testing.T) {
	cfg := config.HandoffSummaryConfig{MaxMiddleExcerptTokens: 1000} // ceiling = 4000 bytes

	budget := newSummaryBudget(cfg, 1_000_000) // proportional term would be 500,000

	assert.Equal(t, 4000, budget.MiddleExcerptMaxBytes)
}

// TestNewSummaryBudget_ScalesProportionallyToTranscriptSize verifies the
// budget is genuinely proportional -- not a flat ceiling -- for transcripts
// that fall under the ceiling: a short transcript gets a smaller budget than
// a longer one, and both equal totalTranscriptBytes/2.
func TestNewSummaryBudget_ScalesProportionallyToTranscriptSize(t *testing.T) {
	cfg := config.HandoffSummaryConfig{MaxMiddleExcerptTokens: 100000} // ceiling = 400,000 bytes, well above both cases below

	shortBudget := newSummaryBudget(cfg, 2000)
	longBudget := newSummaryBudget(cfg, 20000)

	assert.Equal(t, 1000, shortBudget.MiddleExcerptMaxBytes)
	assert.Equal(t, 10000, longBudget.MiddleExcerptMaxBytes)
	assert.Less(t, shortBudget.MiddleExcerptMaxBytes, longBudget.MiddleExcerptMaxBytes,
		"a short transcript should get a smaller excerpt budget than a long one")
}

// TestSumContentBytes_SumsAllMessageContentLengths verifies the helper
// newSummaryBudget's call site uses to compute totalTranscriptBytes from the
// raw (pre-pruning, pre-windowing) messages slice.
func TestSumContentBytes_SumsAllMessageContentLengths(t *testing.T) {
	messages := []claudeproc.ClaudeConversationMessage{
		{Role: "user", Content: strings.Repeat("a", 100)},
		{Role: "assistant", Content: strings.Repeat("b", 250)},
	}

	assert.Equal(t, 350, sumContentBytes(messages))
}

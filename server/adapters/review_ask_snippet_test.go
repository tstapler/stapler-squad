package adapters

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	queuepkg "github.com/tstapler/stapler-squad/session/queue"
)

func TestAskSnippet_should_ShowCommand_When_HookBackedApproval(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending, Context: "Claude Code file permission prompt"}
	meta := map[string]string{"tool_input_command": "rm -rf build/", "escalation_reason": "destructive"}
	assert.Equal(t, "rm -rf build/", askSnippet(item, meta))
}

func TestAskSnippet_should_FallBackToFileThenReason_When_NoCommand(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}
	assert.Equal(t, "/etc/hosts", askSnippet(item, map[string]string{"tool_input_file": "/etc/hosts", "escalation_reason": "x"}))
	assert.Equal(t, "outside workspace", askSnippet(item, map[string]string{"escalation_reason": "outside workspace"}))
}

func TestAskSnippet_should_BeEmpty_When_NoRealAskExists(t *testing.T) {
	t.Parallel()
	for _, r := range []queuepkg.AttentionReason{
		queuepkg.ReasonInputRequired, queuepkg.ReasonErrorState, queuepkg.ReasonTaskComplete,
		queuepkg.ReasonIdle, queuepkg.ReasonUncommittedChanges,
	} {
		item := &queuepkg.ReviewItem{Reason: r, Context: "Selection prompt with numbered options"}
		assert.Empty(t, askSnippet(item, nil), "reason %s must not echo the pattern label", r)
	}
	// A scraped approval (no hook metadata) has only a label too.
	assert.Empty(t, askSnippet(&queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending, Context: "label"}, nil))
}

func TestAskSnippet_should_UseContext_When_Stale(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonStale, Context: "No activity for 14m0s - session may be stuck or waiting"}
	assert.Equal(t, item.Context, askSnippet(item, nil))
}

func TestAskSnippet_should_RedactSecrets_When_CommandHoldsToken(t *testing.T) {
	t.Parallel()
	token := "ghp_" + strings.Repeat("a1B2", 6)
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}
	got := askSnippet(item, map[string]string{"tool_input_command": "git push https://x:" + token + "@github.com/o/r"})
	assert.NotContains(t, got, token)
	assert.Contains(t, got, "[redacted]")
}

func TestAskSnippet_should_RedactBeforeTruncating_When_SecretStraddlesTheCut(t *testing.T) {
	t.Parallel()
	token := "ghp_" + strings.Repeat("Zz9Y", 8)
	cmd := strings.Repeat("a", askSnippetMaxRunes-10) + " " + token
	got := askSnippet(&queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}, map[string]string{"tool_input_command": cmd})
	assert.NotContains(t, got, "ghp_")
}

func TestAskSnippet_should_CollapseToOneLineAndTruncateOnRuneBoundary(t *testing.T) {
	t.Parallel()
	cmd := "echo one\n  two\t\tthree " + strings.Repeat("é", 300)
	got := askSnippet(&queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}, map[string]string{"tool_input_command": cmd})
	assert.NotContains(t, got, "\n")
	assert.True(t, strings.HasPrefix(got, "echo one two three é"))
	assert.Equal(t, askSnippetMaxRunes, len([]rune(got)))
	assert.True(t, strings.HasSuffix(got, "…"))
}

func TestReviewItemToProto_should_PopulateAskSnippetWithoutChangingMembershipFields(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{
		SessionID: "s", Reason: queuepkg.ReasonApprovalPending, Priority: queuepkg.PriorityHigh,
		DetectedAt: time.Unix(100, 0), Context: "label",
		Metadata: map[string]string{"tool_input_command": "ls"},
	}
	p := ReviewItemToProto(item, nil)
	assert.Equal(t, "ls", p.AskSnippet)
	assert.Equal(t, "label", p.Context)
	assert.Equal(t, "s", p.SessionId)
}

func TestAskSnippet_should_StripControlAndBidiRunesAndFixInvalidUTF8(t *testing.T) {
	t.Parallel()
	cmd := "ls \x1b[31m\u202erm\u200b -rf \xff"
	got := askSnippet(&queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}, map[string]string{"tool_input_command": cmd})
	assert.Equal(t, "ls [31mrm -rf \uFFFD", got)
}

func TestAskSnippet_should_RedactSecretSplitByControlRune(t *testing.T) {
	t.Parallel()
	token := "ghp_" + strings.Repeat("a1B2", 3) + "\u200b" + strings.Repeat("c3D4", 3)
	got := askSnippet(&queuepkg.ReviewItem{Reason: queuepkg.ReasonApprovalPending}, map[string]string{"tool_input_command": "echo " + token})
	assert.NotContains(t, got, "ghp_")
}

// The same vectors drive the web sanitizer (reviewRowFields.test.ts), so the two cannot drift.
func TestOneLine_should_MatchTheSharedGoldenVectors(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("testdata", "ask_sanitize_vectors.json"))
	require.NoError(t, err)
	var file struct {
		Vectors []struct{ Name, In, Out string }
	}
	require.NoError(t, json.Unmarshal(raw, &file))
	require.NotEmpty(t, file.Vectors)
	for _, v := range file.Vectors {
		assert.Equal(t, v.Out, oneLine(v.In), v.Name)
	}
}

func TestAskSnippet_should_ShowLastMessage_When_IdleCompleteOrQuestion(t *testing.T) {
	t.Parallel()
	for _, r := range []queuepkg.AttentionReason{
		queuepkg.ReasonIdle, queuepkg.ReasonTaskComplete, queuepkg.ReasonInputRequired, queuepkg.ReasonWaitingForUser,
	} {
		item := &queuepkg.ReviewItem{Reason: r, Context: "Claude turn complete - pattern", LastMessage: "Done.\nShould I open a PR?"}
		assert.Equal(t, "Done. Should I open a PR?", askSnippet(item, nil), "reason %s", r)
	}
}

func TestAskSnippet_should_KeepTheEnd_When_LastMessageIsLong(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonTaskComplete, LastMessage: strings.Repeat("x", 500) + " Want me to merge it?"}
	got := askSnippet(item, nil)
	assert.True(t, strings.HasPrefix(got, "…"))
	assert.True(t, strings.HasSuffix(got, "Want me to merge it?"))
	assert.LessOrEqual(t, len([]rune(got)), lastMessageMaxRunes)
}

func TestAskSnippet_should_RedactAndStripSpoofing_When_LastMessageHoldsSecretAndBidi(t *testing.T) {
	t.Parallel()
	token := "ghp_" + strings.Repeat("a1B2", 6)
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonIdle, LastMessage: "token " + token + " \u202eevil\x1b[31m"}
	got := askSnippet(item, nil)
	assert.NotContains(t, got, token)
	assert.NotContains(t, got, "\u202e")
	assert.NotContains(t, got, "\x1b")
}

func TestAskSnippet_should_IgnoreLastMessage_When_ReasonIsNotMessageBased(t *testing.T) {
	t.Parallel()
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonErrorState, LastMessage: "hello"}
	assert.Empty(t, askSnippet(item, nil))
}

func TestAskSnippet_should_RedactSecretsInLastMessage_AndKeepTheEnd(t *testing.T) {
	t.Parallel()
	msg := strings.Repeat("filler words. ", 800) + "set password: hunter2hunter2 then curl -H 'Authorization: Bearer abcDEF0123456789abcdef012' ok?"
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonIdle, LastMessage: msg}
	got := askSnippet(item, nil)
	for _, leak := range []string{"hunter2hunter2", "abcDEF0123456789abcdef012"} {
		assert.NotContains(t, got, leak)
	}
	assert.True(t, strings.HasSuffix(got, "ok?"), got)
}

// A secret split by a zero-width rune only becomes contiguous once oneLine strips it, so the message
// path must redact again after sanitizing.
func TestAskSnippet_should_RedactAfterSanitizing_When_SecretIsSplitByZeroWidth(t *testing.T) {
	t.Parallel()
	tok := "ghp_" + "abcdefghij\u200bklmnopqrstuvwxyz0123"
	item := &queuepkg.ReviewItem{Reason: queuepkg.ReasonTaskComplete, LastMessage: "done " + tok}
	got := askSnippet(item, nil)
	assert.NotContains(t, got, "klmnopqrstuvwxyz0123")
	assert.NotContains(t, got, "abcdefghij")
}

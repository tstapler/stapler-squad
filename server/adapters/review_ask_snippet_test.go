package adapters

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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

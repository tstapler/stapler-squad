package movebundle

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

func TestProjectionFromInstanceData_should_CopyAllowListOnly_When_RecordHasHostLocalFields(t *testing.T) {
	t.Parallel()
	d := domain.InstanceData{
		Title: "fix login", UUID: "7f3c2a10-1111-4222-8333-944455556666",
		Path: "/home/me/secret/repo", Branch: "claudesquad/fix-login", Program: "env X=1 claude --dangerously-skip-permissions",
		ExistingWorktree: "/home/me/wt", AutoYes: true, AutoApprove: true, AutonomousMode: true,
		TmuxPrefix: "ssq_", MainRepoPath: "/home/me/main", ClonedRepoPath: "/home/me/clone",
		GitHubOwner: "o", GitHubRepo: "r", GitHubPRURL: "https://example.com/o/r/pull/1",
		CreatedAt:     time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC),
		Worktree:      domain.GitWorktreeData{BaseCommitSHA: strings.Repeat("a", 40), WorktreePath: "/home/me/wt"},
		ClaudeSession: domain.ClaudeSessionData{ConversationUUID: "11111111-2222-4333-8444-555555555555"},
	}
	p, err := ProjectionFromInstanceData(d, movespec.ProgramClaude)
	require.NoError(t, err)
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	for _, leak := range []string{"/home/me", "dangerously", "ssq_", "auto_yes", "env X=1"} {
		require.NotContains(t, string(raw), leak)
	}
	require.Equal(t, "claudesquad/fix-login", p.Branch)
	require.Equal(t, []string{"https://example.com/o/r/pull/1"}, p.PullRequestURLs)
	require.Equal(t, "11111111-2222-4333-8444-555555555555", p.ClaudeConversationID)
}

func TestProjectionFromInstanceData_should_FailValidation_When_RecordIsUnsafe(t *testing.T) {
	t.Parallel()
	d := domain.InstanceData{Title: "a\nb", UUID: "7f3c2a10-1111-4222-8333-944455556666", Branch: "x"}
	_, err := ProjectionFromInstanceData(d, movespec.ProgramClaude)
	require.ErrorIs(t, err, movespec.ErrInvalidTitle)
}

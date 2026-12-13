package triage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogkernel"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
)

// TestClassifyHeadlessCallError_should_BucketErrorsForLogGrepping covers
// classifyHeadlessCallError's decision table — the 2026-07-24 stuck-triage
// incident required manually reconstructing which failure mode occurred from
// raw timing/text; this test guards that the bucketing logic keeps matching
// its own doc comment.
func TestClassifyHeadlessCallError_should_BucketErrorsForLogGrepping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		err     error
		elapsed time.Duration
		want    string
	}{
		{"pool saturated (queue-wait cap, not the caller's own budget)", headless.ErrPoolSaturated, 5 * time.Minute, "pool_saturated"},
		{"wrapped pool saturated", fmt.Errorf("headless pool: %w", headless.ErrPoolSaturated), 5 * time.Minute, "pool_saturated"},
		{"pool saturated even with elapsed near budget must not fall into the timeout heuristic", headless.ErrPoolSaturated, backlogkernel.TriageCallBudget - time.Second, "pool_saturated"},
		{"idle timeout (stream stalled)", headless.ErrIdleTimeout, 5 * time.Minute, "idle"},
		{"wrapped idle timeout", fmt.Errorf("headless call ended: %w", headless.ErrIdleTimeout), 5 * time.Minute, "idle"},
		{"idle timeout even with elapsed near budget must not fall into the timeout heuristic", headless.ErrIdleTimeout, backlogkernel.TriageCallBudget - time.Second, "idle"},
		{"fan-out ceiling", &headless.FanoutCeilingError{Turns: 700, Subagents: 121, MaxTurns: 600, MaxSubagents: 120}, 40 * time.Minute, "fanout_ceiling"},
		{"wrapped fan-out ceiling near budget must not fall into the timeout heuristic", fmt.Errorf("headless call ended: %w", &headless.FanoutCeilingError{}), backlogkernel.TriageCallBudget - time.Second, "fanout_ceiling"},
		{"cost ceiling exceeded", fmt.Errorf("headless call ended: %w", &headless.CostCeilingError{SpendUSD: 30}), 5 * time.Minute, "cost_ceiling"},
		{"cost ceiling even with elapsed near budget must not fall into the timeout heuristic", headless.ErrCostCeilingExceeded, backlogkernel.TriageCallBudget - time.Second, "cost_ceiling"},
		{"ctx deadline exceeded", context.DeadlineExceeded, 5 * time.Minute, "timeout"},
		{"wrapped ctx deadline exceeded", fmt.Errorf("headless call ended: %w", context.DeadlineExceeded), 5 * time.Minute, "timeout"},
		{"elapsed within budget tail even without deadline error", errors.New("some other error"), 3*time.Hour - 4*time.Second, "timeout"},
		{"ctx canceled (shutdown)", context.Canceled, time.Minute, "shutdown"},
		{"claude binary not found", headless.ErrClaudeNotFound, time.Second, "claude_not_found"},
		{"subprocess start error", headless.ErrSubprocessStart, time.Minute, "subprocess_start_error"},
		{"wrapped subprocess start error", fmt.Errorf("headless runner start: %w: %w", headless.ErrSubprocessStart, errors.New("fork/exec claude: resource temporarily unavailable")), time.Minute, "subprocess_start_error"},
		{"unrelated error, short elapsed", errors.New("boom"), time.Minute, "other"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, classifyHeadlessCallError(tc.err, tc.elapsed, backlogkernel.TriageCallBudget))
		})
	}
}

func TestTruncateErrorDetail_should_RedactAndNormalize_When_ErrorHasSecretsOrWhitespace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"sk- key", "dial failed sk-abcdef123456 end", "dial failed [REDACTED] end"},
		{"bearer", "auth Bearer abcdefgh12 failed", "auth [REDACTED] failed"},
		{"token=", "x token=abc123 y", "x [REDACTED] y"},
		{"case-insensitive PASSWORD=", "x PASSWORD=hunter2", "x [REDACTED]"},
		{"api_key=", "x api_key=hunter2", "x [REDACTED]"},
		{"URL userinfo keeps scheme and host", "GET https://user:pa55@example.com/repo.git failed", "GET https://[REDACTED]@example.com/repo.git failed"},
		{"ghp_ token", "push ghp_" + strings.Repeat("a1", 12) + " denied", "push [REDACTED] denied"},
		{"github_pat_ token", "x github_pat_" + strings.Repeat("A1", 15), "x [REDACTED]"},
		{"slack token", "x xoxb-1234567890-abcdef", "x [REDACTED]"},
		{"AWS access key", "x AKIAIOSFODNN7EXAMPLE y", "x [REDACTED] y"},
		{"JWT", "x eyJhbGciOiJI.eyJzdWIiOiIx.sig_-abc y", "x [REDACTED] y"},
		{"Authorization Basic", "Authorization: Basic dXNlcjpwYXNz", "[REDACTED]"},
		{"colon form", "token: s3cr3tvalue now", "[REDACTED] now"},
		{"JSON form", `body {"token":"s3cr3t","ok":1}`, `body {"[REDACTED]","ok":1}`},
		{"--flag with space", "run --api-key s3cr3t --verbose", "run [REDACTED] --verbose"},
		{"no false positive in ordinary words", "task-management-x", "task-management-x"},
		{"no false positive on bare word token", "token expired for user", "token expired for user"},
		{"whitespace collapsed", "a\n  b\tc", "a b c"},
		{"short passthrough", "short", "short"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, truncateErrorDetail(errors.New(tt.in), maxErrorDetailRunes))
		})
	}

	t.Run("secret straddling the cut is redacted before truncation", func(t *testing.T) {
		t.Parallel()
		in := strings.Repeat("a", maxErrorDetailRunes-5) + " sk-abcdef123456789"
		got := truncateErrorDetail(errors.New(in), maxErrorDetailRunes)
		assert.NotContains(t, got, "sk-")
		assert.Equal(t, maxErrorDetailRunes, utf8.RuneCountInString(got))
	})
}

func TestTruncateErrorDetail_should_CutOnRuneBoundary_When_ErrorExceedsLimit(t *testing.T) {
	t.Parallel()
	got := truncateErrorDetail(errors.New(strings.Repeat("é", 600)), maxErrorDetailRunes)
	assert.Equal(t, maxErrorDetailRunes, utf8.RuneCountInString(got))
	assert.True(t, utf8.ValidString(got))
}

func TestTruncateErrorDetail_should_ReturnEmpty_When_ErrorIsNil(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "", truncateErrorDetail(nil, maxErrorDetailRunes))
}

func TestEndItemSessionForCallError_should_RecordDetailOnlyForOtherBucket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		callErr    error
		wantReason string
		wantDetail string
	}{
		{"unclassified error records detail", errors.New("dial tcp: connection refused"), backlog.TriageEndReasonOther, "dial tcp: connection refused"},
		{"classified pool saturation leaves detail empty", headless.ErrPoolSaturated, "pool_saturated", ""},
		{"classified idle timeout leaves detail empty", headless.ErrIdleTimeout, "idle", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			storage := svctest.CreateTestStorage(t)
			svc := newTestHandlers(t, storage)
			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title: "end-session item", Status: string(domain.BacklogStatusIdea), Priority: 3, RepoPath: t.TempDir(),
			})
			require.NoError(t, err)
			is, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
				ItemID: item.ID, SessionUUID: "headless-triage-" + uuid.New().String(), SessionRole: instance.SessionRoleTriage,
			})
			require.NoError(t, err)

			errType := classifyHeadlessCallError(tt.callErr, time.Minute, backlogkernel.TriageCallBudget)
			svc.endItemSessionForCallError(t.Context(), is.ID, errType, tt.callErr)

			sessions, err := storage.ListItemSessions(t.Context(), item.ID)
			require.NoError(t, err)
			require.Len(t, sessions, 1)
			assert.Equal(t, tt.wantReason, sessions[0].EndReason)
			assert.Equal(t, tt.wantDetail, sessions[0].ErrorDetail)
		})
	}
}

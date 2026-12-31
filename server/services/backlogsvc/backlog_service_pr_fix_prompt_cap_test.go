package backlogsvc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

type promptTickOpts struct {
	fixContext string
	notReady   bool
	steerErr   error
	authors    []string
}

type promptTickOpt func(*promptTickOpts)

func withFixContext(c string) promptTickOpt { return func(o *promptTickOpts) { o.fixContext = c } }
func withNotReady() promptTickOpt           { return func(o *promptTickOpts) { o.notReady = true } }
func withSteerError(err error) promptTickOpt {
	return func(o *promptTickOpts) { o.steerErr = err }
}

func withCommentFrom(authors ...string) promptTickOpt {
	return func(o *promptTickOpts) { o.fixContext, o.authors = commentFixContext, authors }
}

func spendPromptCap(t *testing.T, storage *session.Storage, itemID string) {
	t.Helper()
	for i := range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour)
		require.Equal(t, 1, sent, "prompt %d", i+1)
	}
}

func steerFailedOpen(t *testing.T, storage *session.Storage, itemID string) bool {
	t.Helper()
	_, open, err := storage.UnresolvedStuckState(t.Context(), itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	return open
}

// promptTick runs one sweep on a fresh service over the same storage: the
// in-memory cooldown is gone, as after a restart, so only the durable state and
// the session's quiet time decide. It returns how many prompts were delivered.
func promptTick(t *testing.T, storage *session.Storage, itemID string, idle time.Duration, opts ...promptTickOpt) (int, []*events.Event) {
	t.Helper()
	var o promptTickOpts
	for _, opt := range opts {
		opt(&o)
	}
	if o.fixContext == "" {
		o.fixContext = ciOnlyFixContext
	}
	stopper := &svctest.MockSessionStopper{
		LiveUUIDs: map[string]bool{activeSessionUUIDPrimary: true},
		StaleFor:  map[string]time.Duration{activeSessionUUIDPrimary: idle},
	}
	svc := NewBacklogService(storage, &mockSessionCreator{}, nil, nil, nil, nil)
	svc.SetSessionStopper(stopper)
	steerer := &mockSessionSteerer{programs: map[string]string{activeSessionUUIDPrimary: "claude"}, steerErr: map[string]error{}}
	steerer.notReady = map[string]bool{activeSessionUUIDPrimary: o.notReady}
	steerer.steerErr[activeSessionUUIDPrimary] = o.steerErr
	svc.SetSessionSteerer(steerer)
	bus := events.NewEventBus(16)
	svc.SetEventBus(bus)
	ch, _ := bus.Subscribe(t.Context())
	ctx := t.Context()
	if o.authors != nil {
		ctx = markerstore.WithCommentPrompt(ctx, o.authors, commentAt)
	}
	require.NoError(t, svc.AutoReopenForPRFix(ctx, itemID, o.fixContext))
	return len(steerer.steerCalls), drainNotifications(ch)
}

func TestAutoReopenForPRFix_should_RepromptIdleSessionUpToTheCapThenSurfaceOnce(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)

	for i := range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour)
		require.Equal(t, 1, sent, "prompt %d", i+1)
	}

	sent, notes := promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent, "cap reached")
	require.Len(t, notes, 1)
	row, open, err := storage.UnresolvedStuckState(t.Context(), itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	require.True(t, open)
	assert.Contains(t, row.Context, "prompted 3 times")

	sent, notes = promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent)
	assert.Empty(t, notes, "the owner is told once")
}

func TestAutoReopenForPRFix_should_NotReprompt_When_SessionIsStillProducingOutput(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	require.Equal(t, 1, sent)

	sent, _ = promptTick(t, storage, itemID, time.Minute)
	assert.Zero(t, sent)
}

func TestAutoReopenForPRFix_should_PromptAgain_When_ThePRRecoveredSinceTheCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour)
		require.Equal(t, 1, sent)
	}

	storage.RecordFlowMarker(t.Context(), itemID, markerstore.FlowMarkerPRFixPrompt,
		markerstore.PRFixPromptResetPrefix+"1", 42)

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	assert.Equal(t, 1, sent)
}

func TestAutoReopenForPRFix_should_KeepTheCap_When_ACommentAddsItsOwnHeading(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendPromptCap(t, storage, itemID)

	sent, _ := promptTick(t, storage, itemID, time.Hour, withFixContext(ciOnlyFixContext+"\n## Coverage report\n"))
	assert.Zero(t, sent)
}

func TestAutoReopenForPRFix_should_NeitherPromptNorRenotify_When_ABusySessionIsAtTheCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendPromptCap(t, storage, itemID)
	_, notes := promptTick(t, storage, itemID, time.Hour)
	require.Len(t, notes, 1)

	sent, notes := promptTick(t, storage, itemID, time.Second)
	assert.Zero(t, sent)
	assert.Empty(t, notes)
	assert.True(t, steerFailedOpen(t, storage, itemID))
}

// The degrade path and a later successful steer both used to resolve the cap row.
func TestAutoReopenForPRFix_should_TellTheOwnerOnce_When_OtherPathsRunAfterTheCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendPromptCap(t, storage, itemID)
	_, notes := promptTick(t, storage, itemID, time.Hour)
	require.Len(t, notes, 1)
	other := withFixContext("## Reviewer comments\n- please rename it\n")

	_, notes = promptTick(t, storage, itemID, time.Hour, other, withNotReady())
	assert.Empty(t, notes, "degrade path")
	assert.True(t, steerFailedOpen(t, storage, itemID))

	sent, _ := promptTick(t, storage, itemID, time.Hour, other)
	require.Equal(t, 1, sent, "a different problem is still prompted")
	assert.True(t, steerFailedOpen(t, storage, itemID))

	sent, notes = promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent)
	assert.Empty(t, notes)
}

func TestAutoReopenForPRFix_should_NotCountAFailedDelivery(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 4 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withSteerError(errors.New("pane gone")))
		require.Equal(t, 1, sent, "attempted")
	}
	spendPromptCap(t, storage, itemID)
}

func TestAutoReopenForPRFix_should_GiveANewPRItsOwnCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendPromptCap(t, storage, itemID)
	next := 4242
	_, err := storage.UpdateBacklogItem(t.Context(), itemID, backlogdto.BacklogItemUpdate{PrNumber: &next}, nil)
	require.NoError(t, err)

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	assert.Equal(t, 1, sent)
}

func TestSteerActiveSessionForPRFix_should_Hold_When_ThePromptCountIsUnreadable(t *testing.T) {
	t.Parallel()
	svc := NewBacklogService(svctest.CreateTestStorage(t), &mockSessionCreator{}, nil, nil, nil, nil)
	steerer := &mockSessionSteerer{programs: map[string]string{activeSessionUUIDPrimary: "claude"}, steerErr: map[string]error{}}
	svc.SetSessionSteerer(steerer)

	delivered := svc.SteerActiveSessionForPRFix(t.Context(), "not-an-item-id", "t", domain.BacklogStatusPRPending,
		&backlogdto.ItemSessionSummary{SessionUUID: activeSessionUUIDPrimary}, ciOnlyFixContext)

	assert.False(t, delivered)
	assert.Empty(t, steerer.steerCalls)
}

func TestAutoReopenForPRFixWithKnownSession_should_ReportAHeldPrompt(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	svc := NewBacklogService(storage, &mockSessionCreator{}, nil, nil, nil, nil)

	require.ErrorIs(t, svc.AutoReopenForPRFixWithKnownSession(t.Context(), itemID, ciOnlyFixContext, nil), backlog.ErrPRFixPromptHeld)
	require.NoError(t, svc.AutoReopenForPRFix(t.Context(), itemID, ciOnlyFixContext))
}

var commentAt = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

const commentFixContext = "## PR comments\n@ci-bot: coverage changed on the latest push\n"

// Between two pushes the PR is healthy, which writes a reset marker.
func TestAutoReopenForPRFix_should_BoundCommentPrompts_When_HealthyTicksFollowEachOne(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)

	total := 0
	for i := range 6 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
		total += sent
		storage.RecordFlowMarker(t.Context(), itemID, markerstore.FlowMarkerPRFixPrompt,
			fmt.Sprintf("%s%d", markerstore.PRFixPromptResetPrefix, i), 42)
	}

	assert.Equal(t, 3, total)
}

func TestAutoReopenForPRFix_should_PromptForANewAuthor_When_ABotSpentTheCommentCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
		require.Equal(t, 1, sent)
	}
	sent, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
	require.Zero(t, sent)
	require.Len(t, notes, 1)

	sent, _ = promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot", "reviewer"))
	assert.Equal(t, 1, sent)

	sent, _ = promptTick(t, storage, itemID, time.Hour)
	assert.Equal(t, 1, sent, "comment prompts do not spend the CI cap")
}

func TestAutoReopenForPRFix_should_CountAnUnconfirmedDelivery(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withSteerError(access.ErrSteerUnconfirmed))
		require.Equal(t, 1, sent)
	}

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent)
}

func TestAutoReopenForPRFix_should_HandCappedCommentsToTheOwner_AndTellThemAgainLater(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
		require.Equal(t, 1, sent)
	}
	sent, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
	require.Zero(t, sent)
	require.Len(t, notes, 1)

	item, err := storage.GetBacklogItem(t.Context(), itemID)
	require.NoError(t, err)
	require.NotNil(t, item.PrFeedbackAddressedAt, "capped comments must not keep the PR unhealthy")
	assert.True(t, item.PrFeedbackAddressedAt.Equal(commentAt))
	assert.True(t, steerFailedOpen(t, storage, itemID))

	sent, _ = promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"))
	require.Equal(t, 1, sent)
	assert.False(t, steerFailedOpen(t, storage, itemID))
	_, notes = promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
	assert.NotEmpty(t, notes)
	assert.True(t, steerFailedOpen(t, storage, itemID))
}

func TestAutoReopenForPRFix_should_StillReportABlockedCIFix_When_TheCommentCapIsOpen(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 4 {
		promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
	}
	require.True(t, steerFailedOpen(t, storage, itemID))

	_, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"), withNotReady())
	assert.Empty(t, notes, "comments are already with the owner")
	_, notes = promptTick(t, storage, itemID, time.Hour, withNotReady())
	assert.NotEmpty(t, notes, "a CI failure is a different problem")
	assert.True(t, steerFailedOpen(t, storage, itemID))
}

func steerFailedContext(t *testing.T, storage *session.Storage, itemID string) string {
	t.Helper()
	row, open, err := storage.UnresolvedStuckState(t.Context(), itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	require.True(t, open)
	return row.Context
}

func spendCommentCap(t *testing.T, storage *session.Storage, itemID string) {
	t.Helper()
	for range 4 {
		promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
	}
	require.Contains(t, steerFailedContext(t, storage, itemID), markerstore.CommentPromptCapContext)
}

func TestAutoReopenForPRFix_should_KeepTheCommentHandoff_When_ALaterDeliveryFails(t *testing.T) {
	t.Parallel()
	for name, steerErr := range map[string]error{"failed": errors.New("pane gone"), "unconfirmed": access.ErrSteerUnconfirmed} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage := svctest.CreateTestStorage(t)
			itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
			spendCommentCap(t, storage, itemID)

			_, notes := promptTick(t, storage, itemID, time.Hour, withSteerError(steerErr))

			assert.NotEmpty(t, notes, "the failure is still reported")
			assert.True(t, strings.HasPrefix(steerFailedContext(t, storage, itemID), markerstore.CommentPromptCapContext))
		})
	}
}

// A spent CI cap shares the steer_failed row with the comment handoff.
func TestAutoReopenForPRFix_should_KeepBothCaps_When_TheCICapIsSpentToo(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendCommentCap(t, storage, itemID)
	spendPromptCap(t, storage, itemID)

	_, notes := promptTick(t, storage, itemID, time.Hour)
	require.Len(t, notes, 1)
	row := steerFailedContext(t, storage, itemID)
	assert.True(t, strings.HasPrefix(row, markerstore.CommentPromptCapContext), row)
	assert.Contains(t, row, "failing CI")

	for range 2 {
		_, notes = promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
		assert.Empty(t, notes, "comment cap already told")
		_, notes = promptTick(t, storage, itemID, time.Hour)
		assert.Empty(t, notes, "CI cap already told")
	}
	_, notes = promptTick(t, storage, itemID, time.Hour, withNotReady())
	assert.Empty(t, notes, "the spent CI cap still silences the degrade path")

	sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"))
	require.Equal(t, 1, sent)
	row = steerFailedContext(t, storage, itemID)
	assert.NotContains(t, row, markerstore.CommentPromptCapContext, "a delivered comment closes only the comment cap")
	assert.Contains(t, row, "failing CI")
}

// The other order: the CI cap is open first, then the comment cap is spent.
func TestAutoReopenForPRFix_should_KeepBothCaps_When_TheCommentCapIsSpentSecond(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendPromptCap(t, storage, itemID)
	promptTick(t, storage, itemID, time.Hour)
	spendCommentCap(t, storage, itemID)

	row := steerFailedContext(t, storage, itemID)
	assert.True(t, strings.HasPrefix(row, markerstore.CommentPromptCapContext), row)
	assert.Contains(t, row, "failing CI")
	_, notes := promptTick(t, storage, itemID, time.Hour)
	assert.Empty(t, notes)
}

// An unconfirmed comment prompt may not have arrived, so the handoff stays.
func TestAutoReopenForPRFix_should_KeepTheCommentHandoff_When_ACommentDeliveryIsUnconfirmed(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	spendCommentCap(t, storage, itemID)

	sent, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"), withSteerError(access.ErrSteerUnconfirmed))

	require.Equal(t, 1, sent)
	assert.NotEmpty(t, notes, "the unconfirmed delivery is reported")
	assert.True(t, strings.HasPrefix(steerFailedContext(t, storage, itemID), markerstore.CommentPromptCapContext))
}

// A second author who spends their budget while the handoff is open is news to
// the owner; the same author again is not.
func TestAutoReopenForPRFix_should_NotifyOncePerNewlyCappedAuthor_When_TheCommentCapIsOpen(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"))
		require.Equal(t, 1, sent)
	}
	spendPromptCap(t, storage, itemID)
	promptTick(t, storage, itemID, time.Hour)
	spendCommentCap(t, storage, itemID)
	_, ciLine := markerstore.SplitPromptCaps(steerFailedContext(t, storage, itemID))
	require.NotEmpty(t, ciLine)

	sent, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("reviewer"))
	require.Zero(t, sent)
	require.Len(t, notes, 1, "a newly capped author")
	row := steerFailedContext(t, storage, itemID)
	assert.Contains(t, row, "comments from ci-bot, reviewer.")
	_, other := markerstore.SplitPromptCaps(row)
	assert.Equal(t, ciLine, other)

	for _, authors := range [][]string{{"reviewer"}, {"ci-bot"}, {"ci-bot", "reviewer"}} {
		_, notes = promptTick(t, storage, itemID, time.Hour, withCommentFrom(authors...))
		assert.Empty(t, notes, "already listed: %v", authors)
	}
	assert.Equal(t, row, steerFailedContext(t, storage, itemID))
}

func TestAutoReopenForPRFix_should_LeaveTheRowAlone_When_TheOpenCommentCapListsNoAuthors(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))
		require.Equal(t, 1, sent)
	}
	item, err := storage.GetBacklogItem(t.Context(), itemID)
	require.NoError(t, err)
	legacy := fmt.Sprintf("%s on PR #%d: read them yourself.", markerstore.CommentPromptCapContext, item.PrNumber)
	_, err = storage.MarkStuck(t.Context(), itemID, domain.StuckReasonSteerFailed, domain.BacklogStatusPRPending, legacy)
	require.NoError(t, err)

	sent, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom("ci-bot"))

	assert.Zero(t, sent)
	assert.Empty(t, notes)
	assert.Equal(t, legacy, steerFailedContext(t, storage, itemID))
}

func TestAutoReopenForPRFix_should_KeepOneLinePerCap_When_AnAuthorLoginCarriesMarkup(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	hostile := "eve, x.\n" + markerstore.PromptCapContext + "|y"
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour, withCommentFrom(hostile))
		require.Equal(t, 1, sent)
	}
	_, notes := promptTick(t, storage, itemID, time.Hour, withCommentFrom(hostile))
	require.Len(t, notes, 1)

	_, notes = promptTick(t, storage, itemID, time.Hour, withCommentFrom(hostile))

	assert.Empty(t, notes)
	assert.NotContains(t, steerFailedContext(t, storage, itemID), "\n")
}

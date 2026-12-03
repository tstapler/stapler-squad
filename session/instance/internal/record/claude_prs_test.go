package record

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestSetHistoryInfo_should_FireTheCallbackOutsideTheLock_OnlyWhenTheUUIDChanges(t *testing.T) {
	t.Parallel()
	r := &Record{}
	var seen []string
	// The callback reads under the conversation lock, so it deadlocks if fired while that is held.
	r.SetClaudeSessionIDSavedCallback(func() { seen = append(seen, r.GetConversationUUID()) })

	assert.True(t, SetHistoryInfo(r, "a", "h1"))
	assert.False(t, SetHistoryInfo(r, "a", "h1"), "unchanged")
	assert.True(t, SetHistoryInfo(r, "a", "h2"), "path only")
	assert.True(t, SetHistoryInfo(r, "b", "h2"))

	assert.Equal(t, []string{"a", "b"}, seen)
	assert.Equal(t, "h2", HistoryFile(r))
}

func TestClaudeSessionWriters_should_FireTheCallbackAsBefore(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.Title = "t"
	fired := 0
	r.SetClaudeSessionIDSavedCallback(func() {
		r.HasClaudeSession() // deadlocks if fired under the conversation lock
		fired++
	})

	r.SetClaudeConversationUUID("a")
	r.SetClaudeConversationUUID("a")
	assert.Equal(t, 1, fired, "an unchanged UUID does not fire")

	r.RecordPortedClaudeSession("b", "/w")
	assert.Equal(t, 2, fired)
	got := r.GetClaudeSession()
	assert.Equal(t, "b", got.ConversationUUID)
	assert.Equal(t, "t", got.ProjectName)
	assert.Equal(t, "/w", got.Metadata["working_dir"])

	r.WithClaudeSession(func(d *domain.ClaudeSessionData) { d.ConversationUUID = "c" })
	assert.Equal(t, 2, fired, "WithClaudeSession never fires")
	assert.Equal(t, "c", r.GetClaudeConversationUUID())
	assert.Equal(t, "", CommitConversation(&Record{}, "x", "y"), "the published title")
}

func TestGetClaudeSession_should_ReturnACopy(t *testing.T) {
	t.Parallel()
	r := &Record{}
	assert.Nil(t, r.GetClaudeSession())
	*ClaudeSessionRef(r) = &domain.ClaudeSessionData{ConversationUUID: "a", Metadata: map[string]string{"k": "v"}}

	got := r.GetClaudeSession()
	got.ConversationUUID, got.Metadata["k"] = "mutated", "mutated"

	assert.Equal(t, "a", r.GetConversationUUID())
	assert.Equal(t, "v", r.GetClaudeSession().Metadata["k"])
}

func TestClearAndForget_should_DifferOnTheHistoryFlagAndClearedTime(t *testing.T) {
	t.Parallel()
	r := &Record{}
	CommitConversation(r, "a", "h")

	ForgetResumeConversation(r)
	assert.False(t, r.HasClaudeSession())
	assert.True(t, EverHadHistory(r))
	assert.True(t, ConversationClearedAt(r).IsZero())

	before := time.Now()
	r.ClearConversationState()
	assert.False(t, EverHadHistory(r))
	assert.False(t, ConversationClearedAt(r).Before(before))

	SetConversationClearedAt(r, time.Unix(5, 0))
	assert.Equal(t, time.Unix(5, 0), ConversationClearedAt(r))
}

// Run under -race: every access to the conversation state goes through its lock.
func TestClaudeState_should_NotRace_When_UsedConcurrently(t *testing.T) {
	t.Parallel()
	r := &Record{}
	publish(r)
	var wg sync.WaitGroup
	for _, work := range []func(){
		func() { SetHistoryInfo(r, "a", "h") },
		func() { SetHistoryInfo(r, "b", "i") },
		func() { r.ClearConversationState() },
		func() { ForgetResumeConversation(r) },
		func() { CommitConversation(r, "c", "j") },
		func() { CommitReviveOutcome(r, domain.ReviveOutcomeResumeLive) },
		func() { r.SetClaudeSession(&domain.ClaudeSessionData{}) },
		func() { r.GetClaudeSession() },
		func() { r.GetConversationUUID() },
		func() { HistoryFile(r) },
		func() { EverHadHistory(r) },
		func() { ConversationClearedAt(r) },
		func() { SetConversationClearedAt(r, time.Unix(1, 0)) },
		func() { r.SetClaudeConversationUUID("d") },
		func() { r.RecordPortedClaudeSession("e", "/w") },
		func() { r.WithClaudeSession(func(d *domain.ClaudeSessionData) { d.ProjectName = "p" }) },
		func() { r.SetClaudeSessionIDSavedCallback(func() {}) },
		r.MarkViewed,
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				work()
			}
		}()
	}
	wg.Wait()
}

func TestAttachPRLocked_should_BeIdempotentAndRefuseWithoutAUUIDOrAtTheCap(t *testing.T) {
	t.Parallel()
	r := &Record{}
	_, added, err := AttachPRLocked(r, testRef(t, 1), domain.AttachSourceManual, domain.PRInitial{}, quietPRHooks)
	assert.ErrorIs(t, err, domain.ErrNoSessionUUID)
	assert.False(t, added)

	r.UUID = "u"
	attached(1)(t, r)
	_, added, err = AttachPRLocked(r, testRef(t, 1), domain.AttachSourceManual, domain.PRInitial{}, quietPRHooks)
	assert.NoError(t, err)
	assert.False(t, added)

	for n := 2; n <= domain.MaxSessionPRLinks; n++ {
		attached(n)(t, r)
	}
	_, _, err = AttachPRLocked(r, testRef(t, domain.MaxSessionPRLinks+1), domain.AttachSourceManual, domain.PRInitial{}, quietPRHooks)
	assert.ErrorIs(t, err, domain.ErrSessionPRLinkCap)
}

func TestPRHooks_should_CountUnderTheLockAndReportTheActiveChangeAfterIt(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.UUID, r.Title = "u", "t"
	var counts []int
	var changes [][2]int
	h := PRHooks{
		LinkAdded: func(n int) {
			assert.False(t, MuRef(r).TryRLock(), "the count is observed under the lock")
			counts = append(counts, n)
		},
		ActiveChanged: func(title string, from, to int) {
			if assert.True(t, MuRef(r).TryLock(), "the change is reported after the lock is released") {
				MuRef(r).Unlock()
			}
			assert.Equal(t, "t", title)
			changes = append(changes, [2]int{from, to})
		},
	}
	_, _, err := AttachPRLocked(r, testRef(t, 1), domain.AttachSourceManual, domain.PRInitial{}, h)
	require.NoError(t, err)
	_, _, err = AttachPRLocked(r, testRef(t, 2), domain.AttachSourceManual, domain.PRInitial{}, h)
	require.NoError(t, err)
	assert.True(t, PinPR(r, testRef(t, 2), true, h))
	assert.True(t, DetachPR(r, testRef(t, 2), h))

	assert.Equal(t, []int{1, 2}, counts)
	require.NotEmpty(t, changes)
	assert.Equal(t, [2]int{0, 1}, changes[0])
	assert.Equal(t, [2]int{2, 1}, changes[len(changes)-1])
}

func TestPRWriters_should_ReportAMissingRef(t *testing.T) {
	t.Parallel()
	r := &Record{}
	ref := testRef(t, 7)
	assert.False(t, MutatePR(r, ref, quietPRHooks, func(*domain.PRView) { t.Error("no view to mutate") }))
	assert.False(t, PinPR(r, ref, true, quietPRHooks))
	assert.False(t, DetachPR(r, ref, quietPRHooks))
}

func TestDetachPR_should_KeepTheScalars_When_TheLegacyNumberIsUnrepresented(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.UUID = "u"
	attached(1)(t, r)
	r.LegacyPRUnrepresented, r.GitHubPRNumber = true, 9

	require.True(t, DetachPR(r, testRef(t, 1), quietPRHooks))
	assert.Equal(t, 9, r.GitHubPRNumber)
	assert.True(t, r.LegacyPRUnrepresented)
}

func TestStoreScannedPR_should_KeepTheTerminalFlag_When_TheNumberIsUnchanged(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.GitHubPRNumber, r.GitHubPRStatusTerminal = 2, true

	assert.False(t, StoreScannedPR(r, "u", 2))
	assert.True(t, r.GitHubPRStatusTerminal)
	assert.True(t, StoreScannedPR(r, "u", 3))
	assert.False(t, r.GitHubPRStatusTerminal)
}

func TestReconcilePRMirror_should_ReportSkippedAndDrift(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.UUID = "u"
	skipped, drift := ReconcilePRMirror(r, quietPRHooks, inMemoryDrift)
	assert.False(t, skipped || drift, "no links")

	attached(1)(t, r)
	skipped, drift = ReconcilePRMirror(r, quietPRHooks, inMemoryDrift)
	assert.False(t, skipped || drift, "already projected")

	r.GitHubPRNumber = 99
	_, drift = ReconcilePRMirror(r, quietPRHooks, inMemoryDrift)
	assert.True(t, drift, "the in-memory fields differed")
	assert.Equal(t, 1, r.GitHubPRNumber)

	var asked domain.LegacyPRMirror
	_, drift = ReconcilePRMirror(r, quietPRHooks, func(want domain.LegacyPRMirror, _ bool) bool { asked = want; return true })
	assert.True(t, drift, "the stored columns differ")
	assert.Equal(t, 1, asked.Number)

	r.GitHubPRNumber = 99
	_, drift = ReconcilePRMirror(r, quietPRHooks, func(domain.LegacyPRMirror, bool) bool { return false })
	assert.False(t, drift, "the stored columns already match")
	assert.Equal(t, 1, r.GitHubPRNumber, "the fields are fixed either way")

	r.LegacyPRUnrepresented = true
	skipped, drift = ReconcilePRMirror(r, quietPRHooks, inMemoryDrift)
	assert.True(t, skipped)
	assert.False(t, drift)
}

func TestUpdatePRStatus_should_ReportWhatChanged(t *testing.T) {
	t.Parallel()
	r := &Record{}
	got := r.UpdatePRStatus(domain.PRStatusUpdate{Priority: "blocking"})
	assert.Equal(t, domain.PRUpdateResult{PriorityChanged: true}, got)
	got = r.UpdatePRStatus(domain.PRStatusUpdate{Priority: "blocking", CheckConclusion: "failure"})
	assert.Equal(t, domain.PRUpdateResult{CheckConclusionChanged: true}, got)
}

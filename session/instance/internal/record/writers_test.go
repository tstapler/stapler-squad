package record

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

var quietPRHooks = PRHooks{LinkAdded: func(int) {}, ActiveChanged: func(string, int, int) {}}

// inMemoryDrift is ReconcilePRMirror's verdict when the stored columns are unknown.
func inMemoryDrift(_ domain.LegacyPRMirror, differed bool) bool { return differed }

func testRef(t testing.TB, number int) domain.PRRef {
	t.Helper()
	ref, err := domain.NewPRRef("github.com", "acme", "app", number)
	require.NoError(t, err)
	return ref
}

// writerCase is one writer: arrange prepares the record before the initial snapshot, unpublished
// changes it afterwards, write runs the writer, and published reports whether the published
// snapshot shows the write.
type writerCase struct {
	name        string
	arrange     func(t *testing.T, r *Record)
	unpublished func(r *Record)
	write       func(t *testing.T, r *Record)
	published   func(s *domain.InstanceSnapshot) bool
}

func newPublished(t *testing.T, c writerCase) *Record {
	t.Helper()
	r := &Record{}
	r.UUID, r.Title = "uuid", "title"
	if c.arrange != nil {
		c.arrange(t, r)
	}
	publish(r) // an initial snapshot, so a writer that forgets to publish leaves a stale one
	if c.unpublished != nil {
		c.unpublished(r)
	}
	return r
}

func attached(numbers ...int) func(t *testing.T, r *Record) {
	return func(t *testing.T, r *Record) {
		for _, n := range numbers {
			_, _, err := AttachPRLocked(r, testRef(t, n), domain.AttachSourceManual, domain.PRInitial{}, quietPRHooks)
			require.NoError(t, err)
		}
	}
}

func writerCases() []writerCase {
	at := time.Unix(1700000000, 0)
	return []writerCase{
		{name: "SetMCPServerURL", write: func(_ *testing.T, r *Record) { r.SetMCPServerURL("u") },
			published: func(s *domain.InstanceSnapshot) bool { return s.MCPServerURL == "u" }},
		{name: "SetContextHealth", write: func(_ *testing.T, r *Record) { r.SetContextHealth(domain.ContextHealthVerdict{Reason: "why"}) },
			published: func(s *domain.InstanceSnapshot) bool { return s.ContextHealth.Reason == "why" }},
		{name: "SetArtifacts", write: func(_ *testing.T, r *Record) { r.SetArtifacts(&domain.SessionArtifactsBlob{}) },
			published: func(s *domain.InstanceSnapshot) bool { return s.Artifacts != nil }},
		{name: "SetAutonomousTurn", write: func(_ *testing.T, r *Record) { r.SetAutonomousTurn(2, 5) },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.Autonomous.AutonomousTurn == 2 && s.Autonomous.AutonomousMaxTurns == 5
			}},
		{name: "SetAutonomousMode",
			arrange: func(_ *testing.T, r *Record) { r.AutonomousStopReason = domain.StopReasonDone },
			write:   func(_ *testing.T, r *Record) { r.SetAutonomousMode(true, "") },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.Autonomous.AutonomousMode && s.Autonomous.AutonomousStopReason == ""
			}},
		{name: "SetAutonomousComplete",
			arrange: func(_ *testing.T, r *Record) { r.AutonomousMode, r.AutonomousTurn = true, 3 },
			write:   func(_ *testing.T, r *Record) { r.SetAutonomousComplete(true) },
			published: func(s *domain.InstanceSnapshot) bool {
				return !s.Autonomous.AutonomousMode && s.Autonomous.AutonomousTurn == 0 && s.Autonomous.AutonomousOutcome == "done"
			}},
		{name: "SetAutonomousStopped",
			arrange: func(_ *testing.T, r *Record) { r.AutonomousMode = true },
			write: func(t *testing.T, r *Record) {
				require.NoError(t, r.SetAutonomousStopped(domain.StopReasonDone))
			},
			published: func(s *domain.InstanceSnapshot) bool {
				return !s.Autonomous.AutonomousMode && s.Autonomous.AutonomousOutcome == "done" && s.Autonomous.AutonomousStopReason == domain.StopReasonDone
			}},
		{name: "SetAutonomousStoppedQuiet",
			arrange: func(_ *testing.T, r *Record) { r.AutonomousOutcome = "stuck" },
			write: func(t *testing.T, r *Record) {
				require.NoError(t, r.SetAutonomousStoppedQuiet(domain.StopReasonDone))
			},
			published: func(s *domain.InstanceSnapshot) bool {
				return s.Autonomous.AutonomousOutcome == "" && s.Autonomous.AutonomousStopReason == domain.StopReasonDone
			}},
		{name: "SetAutonomousStopObserved",
			arrange: func(_ *testing.T, r *Record) { r.AutonomousMode, r.AutonomousTurn = true, 3 },
			write: func(t *testing.T, r *Record) {
				require.NoError(t, r.SetAutonomousStopObserved(domain.StopReasonDone))
			},
			published: func(s *domain.InstanceSnapshot) bool {
				return s.Autonomous.AutonomousMode && s.Autonomous.AutonomousTurn == 0 && s.Autonomous.AutonomousStopReason == domain.StopReasonDone
			}},
		{name: "ClearAutonomousStopReason",
			arrange:   func(_ *testing.T, r *Record) { r.AutonomousStopReason = domain.StopReasonDone },
			write:     func(t *testing.T, r *Record) { require.NoError(t, r.ClearAutonomousStopReason()) },
			published: func(s *domain.InstanceSnapshot) bool { return s.Autonomous.AutonomousStopReason == "" }},
		{name: "StoreGitHubPRScalars", write: func(_ *testing.T, r *Record) { StoreGitHubPRScalars(r, "u", 4) },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.GitHub.GitHubPRURL == "u" && s.GitHub.GitHubPRNumber == 4
			}},
		{name: "StoreGitHubPRNumber", write: func(_ *testing.T, r *Record) { StoreGitHubPRNumber(r, 6) },
			published: func(s *domain.InstanceSnapshot) bool { return s.GitHub.GitHubPRNumber == 6 }},
		{name: "SetLastPRStatusCheck", write: func(_ *testing.T, r *Record) { r.SetLastPRStatusCheck(at) },
			published: func(s *domain.InstanceSnapshot) bool { return s.GitHub.LastPRStatusCheck.Equal(at) }},
		{name: "SetArchivedAtLocked",
			arrange: func(_ *testing.T, r *Record) { r.Pinned = true },
			write:   func(_ *testing.T, r *Record) { SetArchivedAtLocked(r, &at) },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.ArchivedAt != nil && !s.Pinned
			}},
		{name: "ArchiveAtIfNilLocked", write: func(t *testing.T, r *Record) { ArchiveAtIfNilLocked(r, at) },
			published: func(s *domain.InstanceSnapshot) bool { return s.ArchivedAt != nil }},
		{name: "StoreAltScreenActive", write: func(_ *testing.T, r *Record) { StoreAltScreenActive(r, true) },
			published: func(s *domain.InstanceSnapshot) bool { return s.AltScreenActive && s.AltScreenBootstrapped }},
		{name: "SetLastAddedToQueue", write: func(_ *testing.T, r *Record) { r.SetLastAddedToQueue(at) },
			published: func(s *domain.InstanceSnapshot) bool { return s.LastAddedToQueue.Equal(at) }},
		{name: "SetPinned", write: func(t *testing.T, r *Record) { require.NoError(t, r.SetPinned(true)) },
			published: func(s *domain.InstanceSnapshot) bool { return s.Pinned && !s.UpdatedAt.IsZero() }},
		{name: "StoreInitialPromptSentAt", write: func(_ *testing.T, r *Record) { StoreInitialPromptSentAt(r, at) },
			published: func(s *domain.InstanceSnapshot) bool { return s.InitialPromptSentAt.Equal(at) }},
		{name: "SetAutoYes", write: func(_ *testing.T, r *Record) { r.SetAutoYes(true) },
			published: func(s *domain.InstanceSnapshot) bool { return s.AutoYes }},
		{name: "StoreAutoApprove", write: func(t *testing.T, r *Record) { require.NoError(t, StoreAutoApprove(r, true)) },
			published: func(s *domain.InstanceSnapshot) bool { return s.AutoApprove }},
		{name: "SetCategory", write: func(_ *testing.T, r *Record) { r.SetCategory("c") },
			published: func(s *domain.InstanceSnapshot) bool { return s.Category == "c" }},
		{name: "SetNote", write: func(_ *testing.T, r *Record) { r.SetNote("n") },
			published: func(s *domain.InstanceSnapshot) bool { return s.Note == "n" && !s.UpdatedAt.IsZero() }},
		{name: "SetWorkingDir", write: func(_ *testing.T, r *Record) { r.SetWorkingDir("d") },
			published: func(s *domain.InstanceSnapshot) bool { return s.WorkingDir == "d" }},
		{name: "SetPauseReason", write: func(_ *testing.T, r *Record) { r.SetPauseReason("p") },
			published: func(s *domain.InstanceSnapshot) bool { return s.PauseReason == "p" }},
		{name: "SetExitReason", write: func(_ *testing.T, r *Record) { r.SetExitReason("e") },
			published: func(s *domain.InstanceSnapshot) bool { return s.ExitReason == "e" }},
		{name: "ForceStatus", write: func(_ *testing.T, r *Record) { r.ForceStatus(domain.Paused) },
			published: func(s *domain.InstanceSnapshot) bool { return s.Status == domain.Paused && !s.UpdatedAt.IsZero() }},
		{name: "TryForceStatusIfEpoch",
			write: func(t *testing.T, r *Record) {
				r.TryForceStatusIfEpoch(0, domain.Failed, "why")
			},
			published: func(s *domain.InstanceSnapshot) bool { return s.Status == domain.Failed }},
		{name: "TryStartRetry",
			arrange:   func(_ *testing.T, r *Record) { r.Status = domain.Failed },
			write:     func(_ *testing.T, r *Record) { r.TryStartRetry() },
			published: func(s *domain.InstanceSnapshot) bool { return s.Status == domain.Creating }},
		{name: "MarkPermanentlyFailed", write: func(_ *testing.T, r *Record) { MarkPermanentlyFailed(r) },
			published: func(s *domain.InstanceSnapshot) bool { return s.Status == domain.PermanentlyFailed }},
		{name: "ClearConversationState",
			arrange: func(_ *testing.T, r *Record) { r.HistoryFilePath, r.EverHadConversationHistory = "h", true },
			write:   func(_ *testing.T, r *Record) { r.ClearConversationState() },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.HistoryFilePath == "" && !s.EverHadConversationHistory
			}},
		{name: "ForgetResumeConversation",
			arrange: func(_ *testing.T, r *Record) {
				r.SetClaudeSession(&domain.ClaudeSessionData{ConversationUUID: "c"})
				r.HistoryFilePath = "h"
			},
			write:     func(_ *testing.T, r *Record) { ForgetResumeConversation(r) },
			published: func(s *domain.InstanceSnapshot) bool { return s.HistoryFilePath == "" }},
		{name: "CommitConversation", write: func(_ *testing.T, r *Record) { CommitConversation(r, "c", "h") },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.HistoryFilePath == "h" && s.EverHadConversationHistory
			}},
		{name: "CommitReviveOutcome", write: func(_ *testing.T, r *Record) { CommitReviveOutcome(r, domain.ReviveOutcomeResumeLive) },
			published: func(s *domain.InstanceSnapshot) bool { return s.LastReviveOutcome == domain.ReviveOutcomeResumeLive }},
		{name: "SetHistoryInfo", write: func(_ *testing.T, r *Record) { SetHistoryInfo(r, "c", "h") },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.HistoryFilePath == "h" && s.EverHadConversationHistory
			}},
		{name: "AttachPRLocked", write: func(t *testing.T, r *Record) { attached(1)(t, r) },
			published: func(s *domain.InstanceSnapshot) bool { return len(s.GitHub.PRs) == 1 && s.GitHub.GitHubPRNumber == 1 }},
		{name: "MutatePR", arrange: attached(1),
			write: func(t *testing.T, r *Record) {
				MutatePR(r, testRef(t, 1), quietPRHooks, func(v *domain.PRView) { v.Title = "new" })
			},
			published: func(s *domain.InstanceSnapshot) bool { return s.GitHub.PRs[0].Title == "new" }},
		{name: "PinPR", arrange: attached(1, 2),
			write:     func(t *testing.T, r *Record) { PinPR(r, testRef(t, 1), true, quietPRHooks) },
			published: func(s *domain.InstanceSnapshot) bool { return s.GitHub.PRs[0].Pinned }},
		{name: "DetachPR", arrange: attached(1),
			write: func(t *testing.T, r *Record) { DetachPR(r, testRef(t, 1), quietPRHooks) },
			published: func(s *domain.InstanceSnapshot) bool {
				return len(s.GitHub.PRs) == 0 && s.GitHub.GitHubPRNumber == 0
			}},
		{name: "StoreScannedPR",
			arrange: func(_ *testing.T, r *Record) { r.GitHubPRNumber, r.GitHubPRStatusTerminal = 1, true },
			write:   func(_ *testing.T, r *Record) { StoreScannedPR(r, "u", 2) },
			published: func(s *domain.InstanceSnapshot) bool {
				return s.GitHub.GitHubPRNumber == 2 && !s.GitHub.GitHubPRStatusTerminal
			}},
		// The snapshot projects the active PR on its own, so publication shows through a field
		// changed behind the snapshot's back.
		{name: "ReconcilePRMirror", arrange: attached(1),
			unpublished: func(r *Record) { r.GitHubPRNumber, r.Note = 99, "behind" },
			write:       func(_ *testing.T, r *Record) { ReconcilePRMirror(r, quietPRHooks, inMemoryDrift) },
			published:   func(s *domain.InstanceSnapshot) bool { return s.Note == "behind" }},
		{name: "UpdatePRStatus", arrange: attached(1),
			write: func(_ *testing.T, r *Record) {
				r.UpdatePRStatus(domain.PRStatusUpdate{State: "open", Priority: "blocking"})
			},
			published: func(s *domain.InstanceSnapshot) bool {
				return s.GitHub.GitHubPRPriority == "blocking" && s.GitHub.PRs[0].State == domain.PRStateOpen
			}},
	}
}

func TestRecordMovedWriters_should_PublishTheSnapshot_When_TheyReturn(t *testing.T) {
	t.Parallel()
	for _, c := range writerCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newPublished(t, c)
			require.False(t, c.published(Snapshot(r)), "the case must start unpublished")

			c.write(t, r)

			assert.True(t, c.published(Snapshot(r)))
		})
	}
}

// Run under -race: every writer must take the instance lock, since the legacy writer racing it
// builds a snapshot, which reads every mutable field.
func TestRecordMovedWriters_should_NotRaceALegacyWriter_When_ThereIsNoActor(t *testing.T) {
	t.Parallel()
	for _, c := range writerCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newPublished(t, c)
			var wg sync.WaitGroup
			wg.Add(1)
			started := make(chan struct{})
			go func() {
				defer wg.Done()
				close(started)
				for range 50 {
					r.MarkViewed()
				}
			}()
			<-started
			c.write(t, r)
			wg.Wait()
		})
	}
}

// A record with a bound mailbox queues its writers there instead of running them inline.
func TestRecordWriters_should_QueueOnTheMailbox_When_OneIsBound(t *testing.T) {
	t.Parallel()
	r := &Record{}
	m := NewMailbox()
	done := make(chan struct{})
	// Sent from the announcement: a sender that has seen it must already find the mailbox.
	Bind(r, m, func() {
		go func() {
			defer close(done)
			r.SetNote("queued")
		}()
		require.Eventually(t, func() bool { return m.Pending() == 1 }, 5*time.Second, time.Millisecond)
	})

	Attach(r, m)
	t.Cleanup(m.Stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the queued writer never ran")
	}
	assert.Equal(t, "queued", Snapshot(r).Note)
}

func TestRecordWriters_should_WriteNothingAndReportIt_When_TheActorIsStopped(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.Status = domain.Failed
	m := NewMailbox()
	Bind(r, m, func() {})
	Attach(r, m)
	m.Stop()

	assert.ErrorIs(t, r.SetPinned(true), context.Canceled)
	assert.ErrorIs(t, r.SetAutonomousStopped(domain.StopReasonDone), context.Canceled)
	assert.ErrorIs(t, StoreAutoApprove(r, true), context.Canceled)
	assert.False(t, r.TryForceStatusIfEpoch(0, domain.Failed, "late"))
	_, started := r.TryStartRetry()
	assert.False(t, started)
	assert.False(t, r.Pinned || r.AutoApprove)
}

func TestPost_should_RunInline_When_NoMailboxIsBound(t *testing.T) {
	t.Parallel()
	ran := false
	Post(&Record{}, func() { ran = true })
	assert.True(t, ran)
}

func TestSetPinned_should_RejectAnArchivedSession(t *testing.T) {
	t.Parallel()
	r := &Record{}
	at := time.Unix(1700000000, 0)
	r.ArchivedAt = &at

	assert.ErrorIs(t, r.SetPinned(true), domain.ErrCannotPinArchivedSession)
	assert.False(t, r.Pinned)
	assert.NoError(t, r.SetPinned(false), "unpinning is never refused")
}

func TestArchiveAtIfNilLocked_should_SetOnlyOnce(t *testing.T) {
	t.Parallel()
	r := &Record{}
	first := time.Unix(1700000000, 0)

	assert.True(t, ArchiveAtIfNilLocked(r, first))
	assert.False(t, ArchiveAtIfNilLocked(r, first.Add(time.Hour)))
	assert.Equal(t, first, *Snapshot(r).ArchivedAt)
}

func TestAutonomousStop_should_MapTheReasonToAnOutcome(t *testing.T) {
	t.Parallel()
	for reason, want := range map[domain.StopReason]string{
		domain.StopReasonDone:              "done",
		domain.StopReasonCancelledExternal: "",
		domain.StopReason("anything else"): "stuck",
	} {
		r := &Record{}
		require.NoError(t, r.SetAutonomousStopped(reason))
		assert.Equal(t, want, r.AutonomousOutcome, "reason %q", reason)
	}
	r := &Record{}
	r.SetAutonomousComplete(false)
	assert.Equal(t, "stuck", r.AutonomousOutcome)
}

func TestCreationFence_should_RejectAStaleEpochAndASecondWinner(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.Status = domain.Creating
	assert.Equal(t, uint64(1), r.BumpCreationEpoch())
	assert.Equal(t, uint64(1), r.CreationEpoch())
	assert.Equal(t, uint64(1), *CreationEpochRef(r))

	assert.False(t, r.TryForceStatusIfEpoch(0, domain.Failed, "stale"))
	assert.Empty(t, r.FailureReason())

	assert.True(t, r.TryForceStatusIfEpoch(1, domain.Failed, "real"))
	assert.False(t, r.TryForceStatusIfEpoch(1, domain.Active, ""), "no longer Creating, and not the target")
	assert.True(t, r.TryForceStatusIfEpoch(1, domain.Failed, "same target"), "an already-current target is a win")
	status, reason := r.StatusAndFailureReason()
	assert.Equal(t, domain.Failed, status)
	assert.Equal(t, "same target", reason)
}

func TestTryStartRetry_should_OpenANewEpisode_OnlyFromFailed(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.Status = domain.Active
	_, started := r.TryStartRetry()
	assert.False(t, started)

	r.Status = domain.Failed
	r.CreationProgress = "old"
	before := time.Now()
	epoch, started := r.TryStartRetry()

	require.True(t, started)
	assert.Equal(t, uint64(1), epoch)
	assert.Equal(t, domain.Creating, r.Status)
	assert.Empty(t, r.CreationProgress)
	assert.False(t, r.CreationProgressUpdatedAt().Before(before))
}

func TestCreationProgressAndCancelFunc_should_BeStoredOnTheRecord(t *testing.T) {
	t.Parallel()
	r := &Record{}
	before := time.Now()
	r.SetCreationProgress("cloning")
	assert.Equal(t, "cloning", r.CreationProgress)
	assert.False(t, r.CreationProgressUpdatedAt().Before(before))

	assert.Nil(t, r.CreationCancelFunc())
	cancelled := false
	r.SetCreationCancelFunc(func() { cancelled = true })
	r.CreationCancelFunc()()
	assert.True(t, cancelled)
}

// Run under -race: the fenced values are not in the snapshot, so only their own lock sections
// order these accesses.
func TestCreationFence_should_NotRace_When_ThereIsNoActor(t *testing.T) {
	t.Parallel()
	r := &Record{}
	var wg sync.WaitGroup
	for _, work := range []func(){
		func() { r.BumpCreationEpoch() },
		func() { r.CreationEpoch() },
		func() { r.SetCreationProgress("p") },
		func() { r.CreationProgressUpdatedAt() },
		func() { r.StatusAndFailureReason() },
		func() { r.TryForceStatusIfEpoch(0, domain.Failed, "x") },
		func() { r.SetCreationCancelFunc(func() {}) },
		func() { r.CreationCancelFunc() },
		func() { LiveStatus(r) },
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
	assert.Equal(t, uint64(50), r.CreationEpoch())
}

func TestMarkPermanentlyFailed_should_ReportARepeat(t *testing.T) {
	t.Parallel()
	r := &Record{}
	r.RetryAttempt, r.RetryMaxAttempts = 3, 3

	already, attempt, maxAttempts := MarkPermanentlyFailed(r)
	assert.False(t, already)
	assert.Equal(t, 3, attempt)
	assert.Equal(t, 3, maxAttempts)
	already, _, _ = MarkPermanentlyFailed(r)
	assert.True(t, already)
}

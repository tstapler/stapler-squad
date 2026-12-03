package session

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
)

// hookApprovalFixture is a session with no controller and no terminal prompt, silent long
// enough to be stale: the only sign it is blocked is the approval the hook stored by UUID.
func hookApprovalFixture(t *testing.T) (*ReviewQueuePoller, *instance.Instance, *stubApprovalMetadataProvider) {
	t.Helper()
	poller, _ := newSimpleTestPollerWithManager()
	inst := instance.NewWithData(fields.Data{
		Title:       "hook-only",
		UUID:        "uuid-hook-only",
		Status:      domain.Active,
		CreatedAt:   time.Now().Add(-time.Hour),
		ReviewState: domain.ReviewState{LastMeaningfulOutput: time.Now().Add(-time.Hour)},
	})
	inst.MarkStarted()
	provider := &stubApprovalMetadataProvider{bySessionID: map[string][]domain.ApprovalMetadata{}}
	poller.SetApprovalProvider(provider)
	poller.AddInstance(inst)
	return poller, inst, provider
}

func pendingBash(id string) []domain.ApprovalMetadata {
	return []domain.ApprovalMetadata{{ApprovalID: id, ToolName: "Bash", CreatedAt: time.Now()}}
}

func TestReviewQueuePoller_should_QueueApprovalPending_When_OnlyTheHookReportsIt(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	provider.bySessionID[inst.UUID] = pendingBash("approval-1")

	poller.checkSession(inst, nil)

	item, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, queue.ReasonApprovalPending, item.Reason)
	assert.Equal(t, "approval-1", item.Metadata["pending_approval_id"])
}

// A controller-less session keeps prompt items on a Remove verdict, which must not keep a
// finished approval's buttons alive.
func TestApplyHookApproval_should_DropItem_When_ApprovalFinishedAndAgentIsActive(t *testing.T) {
	t.Parallel()
	poller, inst, _ := hookApprovalFixture(t)
	queueApprovalItem(poller, inst.Title, "finished")
	result := DetectionResult{Action: DetectionActionRemove}

	keepGoing := poller.applyHookApproval(inst.Snapshot(), &result)

	assert.False(t, keepGoing)
	assert.False(t, poller.queue.Has(inst.Title))
}

func queueApprovalItem(p *ReviewQueuePoller, title, approvalID string) {
	p.queue.Add(&queue.ReviewItem{
		SessionID: title, Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh,
		Metadata: map[string]string{"pending_approval_id": approvalID},
	})
}

func orphanedBash(id string) []domain.ApprovalMetadata {
	return []domain.ApprovalMetadata{{ApprovalID: id, ToolName: "Bash", Orphaned: true, CreatedAt: time.Now().Add(-time.Minute)}}
}

func TestApplyHookApproval_should_LetTerminalVerdictWin_When_ApprovalIsOrphaned(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	provider.bySessionID[inst.UUID] = orphanedBash("orphan")

	failed := DetectionResult{Action: DetectionActionAdd, Reason: queue.ReasonErrorState, Priority: queue.PriorityUrgent}
	require.True(t, poller.applyHookApproval(inst.Snapshot(), &failed))
	assert.Equal(t, queue.ReasonErrorState, failed.Reason)

	idle := DetectionResult{Action: DetectionActionSkip}
	require.True(t, poller.applyHookApproval(inst.Snapshot(), &idle))
	assert.Equal(t, queue.ReasonApprovalPending, idle.Reason, "an idle session still shows the orphan")

	queueApprovalItem(poller, inst.Title, "orphan")
	active := DetectionResult{Action: DetectionActionRemove}
	assert.False(t, poller.applyHookApproval(inst.Snapshot(), &active))
	assert.False(t, poller.queue.Has(inst.Title))

	later := DetectionResult{Action: DetectionActionSkip}
	require.True(t, poller.applyHookApproval(inst.Snapshot(), &later))
	assert.Equal(t, DetectionActionSkip, later.Action, "an orphan the agent moved past stays dismissed")
}

func TestApplyHookApproval_should_StaySkipped_When_UserAcknowledgedTheOrphan(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	provider.bySessionID[inst.UUID] = orphanedBash("orphan")
	inst.MarkAcknowledged()
	result := DetectionResult{Action: DetectionActionSkip}

	require.True(t, poller.applyHookApproval(inst.Snapshot(), &result))

	assert.Equal(t, DetectionActionSkip, result.Action)
}

func TestHighestRiskApproval_should_PreferALiveApproval_When_AnOrphanIsRiskier(t *testing.T) {
	t.Parallel()
	got := highestRiskApproval([]domain.ApprovalMetadata{
		{ApprovalID: "orphan", RiskLevel: "critical", Orphaned: true},
		{ApprovalID: "live", RiskLevel: "low"},
	})
	assert.Equal(t, "live", got.ApprovalID)
}

// An item queued moments earlier (stale here, or a terminal-detected prompt) must pick the
// approval up at once instead of waiting out the re-add limit.
func TestReviewQueuePoller_should_AttachApproval_When_ItemWasJustQueued(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	poller.checkSession(inst, nil)
	before, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	require.Equal(t, queue.ReasonStale, before.Reason)

	provider.bySessionID[inst.UUID] = pendingBash("approval-1")
	poller.checkSession(inst, nil)

	item, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, queue.ReasonApprovalPending, item.Reason)
	assert.Equal(t, "approval-1", item.Metadata["pending_approval_id"])

	provider.bySessionID[inst.UUID] = pendingBash("approval-2")
	poller.checkSession(inst, nil)
	item, ok = poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, "approval-2", item.Metadata["pending_approval_id"])

	delete(provider.bySessionID, inst.UUID)
	poller.checkSession(inst, nil)
	if item, ok = poller.queue.Get(inst.Title); ok {
		assert.Empty(t, item.Metadata["pending_approval_id"], "a finished approval must not keep its buttons")
	}
}

// An orphan the user is done with must not be re-attached to a prompt the terminal shows:
// its buttons would resolve nothing while hiding the prompt's context and Skip.
func TestEnrichApprovalMetadata_should_AttachNothing_When_OrphanIsIneligible(t *testing.T) {
	t.Parallel()
	for name, retire := range map[string]func(*ReviewQueuePoller, *instance.Instance){
		"acknowledged": func(_ *ReviewQueuePoller, inst *instance.Instance) { inst.MarkAcknowledged() },
		"dismissed": func(p *ReviewQueuePoller, inst *instance.Instance) {
			p.applyHookApproval(inst.Snapshot(), &DetectionResult{Action: DetectionActionRemove})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			poller, inst, provider := hookApprovalFixture(t)
			provider.bySessionID[inst.UUID] = orphanedBash("orphan")
			retire(poller, inst)
			prompt := func() DetectionResult {
				return DetectionResult{Action: DetectionActionAdd, Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh}
			}
			item := &queue.ReviewItem{SessionID: inst.Title, Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh}

			first := prompt()
			require.True(t, poller.applyHookApproval(inst.Snapshot(), &first))
			poller.enrichApprovalMetadata(item, inst.Snapshot())
			poller.queue.Add(item)
			second := prompt()
			require.True(t, poller.applyHookApproval(inst.Snapshot(), &second))

			assert.Empty(t, item.Metadata[pendingApprovalIDKey])
			assert.False(t, second.NewEpisode, "a repeated prompt must stay subject to grace and the re-add limit")
		})
	}
}

// Resolving one approval acknowledges the session. Another that was already waiting must not
// sit out the grace period, which outlasts the hook's own timeout.
func TestReviewQueuePoller_should_QueueSecondApproval_When_UserJustResolvedTheFirst(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	provider.bySessionID[inst.UUID] = append(pendingBash("approval-1"), pendingBash("approval-2")...)
	poller.checkSession(inst, nil)
	require.True(t, poller.queue.Has(inst.Title))

	provider.bySessionID[inst.UUID] = provider.bySessionID[inst.UUID][1:]
	poller.queue.Remove(inst.Title)
	inst.MarkAcknowledged()
	poller.checkSession(inst, nil)

	item, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, "approval-2", item.Metadata[pendingApprovalIDKey])
}

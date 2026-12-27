package backlogsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

const (
	noAcTriageJSON  = `{"summary":"plan summary","suggestions":[],"tasks":[]}`
	derivedACJSON   = `{"acceptance_criteria":[{"index":0,"text":"go test ./foo passes","status":"pending"}]}`
	emptyDerivation = `{"acceptance_criteria":[]}`
)

func newNoAcItem(t *testing.T, storage interface {
	CreateBacklogItem(context.Context, backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error)
}) *backlogdto.BacklogItemData {
	t.Helper()
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "no ac item", Status: string(domain.BacklogStatusIdea), Priority: 3, RepoPath: t.TempDir(),
	})
	require.NoError(t, err)
	return item
}

func TestTriggerTriage_GeneratesAC_Integration(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	pool := &fakeHeadlessPool{responses: []string{noAcTriageJSON, derivedACJSON}}
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	svc.SetHeadlessPool(pool)
	bus := events.NewEventBus(64)
	svc.SetEventBus(bus)
	subCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch, _ := bus.Subscribe(subCtx)
	item := newNoAcItem(t, storage)

	_, err := svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	var updated *backlogdto.BacklogItemData
	require.Eventually(t, func() bool {
		u, loadErr := storage.GetBacklogItem(t.Context(), item.ID)
		updated = u
		return loadErr == nil && u.Status == string(domain.BacklogStatusReady)
	}, 30*time.Second, 50*time.Millisecond)

	criteria, parseErr := domain.ParseAcCriteria(updated.AcceptanceCriteria)
	require.NoError(t, parseErr)
	require.Len(t, criteria, 1)
	assert.Equal(t, "go test ./foo passes", criteria[0].Text)
	assert.Equal(t, 2, pool.callCount(), "triage call plus one derivation call")
	select {
	case ev := <-ch:
		assert.NotEqual(t, "Triage needs acceptance criteria", ev.NotificationTitle)
	default:
	}
}

func TestTriggerTriage_EscalatesOnUnderivableAC(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	pool := &fakeHeadlessPool{responses: []string{noAcTriageJSON, emptyDerivation}}
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	svc.SetHeadlessPool(pool)
	bus := events.NewEventBus(64)
	svc.SetEventBus(bus)
	subCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch, _ := bus.Subscribe(subCtx)
	item := newNoAcItem(t, storage)

	_, err := svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	var notif *events.Event
	deadline := time.After(30 * time.Second)
	for notif == nil {
		select {
		case ev := <-ch:
			if ev.Type == events.EventNotification {
				notif = ev
			}
		case <-deadline:
			require.FailNow(t, "no owner escalation published")
		}
	}
	assert.Equal(t, "Triage needs acceptance criteria", notif.NotificationTitle)
	assert.Equal(t, int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING), notif.NotificationType)

	updated, loadErr := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, loadErr)
	assert.Equal(t, string(domain.BacklogStatusIdea), updated.Status, "item must stay at idea")
	assert.Empty(t, updated.AcceptanceCriteria)
}

// lockedBuffer is a goroutine-safe slog sink.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// noACLogLinesFor returns structured log records tagged reason=no_acceptance_criteria for itemID.
func noACLogLinesFor(out, itemID string) []string {
	var hits []string
	for _, line := range strings.Split(out, "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue
		}
		if rec["reason"] == reasonNoAcceptanceCriteria && rec["item"] == itemID {
			hits = append(hits, line)
		}
	}
	return hits
}

// TestNoACVerdictReasonAbsentInWindow asserts on the structured log: reason=no_acceptance_criteria
// is emitted only when triage cannot derive criteria (item stays at idea, so no reviewer ever
// grades it), and never when criteria are derived and the item reaches ready.
// Not parallel: it swaps the process-wide slog default.
func TestNoACVerdictReasonAbsentInWindow(t *testing.T) {
	sink := &lockedBuffer{}
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })

	run := func(responses []string) *backlogdto.BacklogItemData {
		storage := svctest.CreateTestStorage(t)
		svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
		svc.SetHeadlessPool(&fakeHeadlessPool{responses: responses})
		item := newNoAcItem(t, storage)
		_, err := svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
		require.NoError(t, err)
		return item
	}

	derivable := run([]string{noAcTriageJSON, derivedACJSON})
	underivable := run([]string{noAcTriageJSON, emptyDerivation})

	require.Eventually(t, func() bool { return len(noACLogLinesFor(sink.String(), underivable.ID)) == 1 },
		30*time.Second, 50*time.Millisecond, "underivable item must log reason=no_acceptance_criteria exactly once")

	// The derivable item finishes via the same goroutine path; wait for its derivation log, then assert absence.
	require.Eventually(t, func() bool { return strings.Contains(sink.String(), "derived acceptance criteria from description") },
		30*time.Second, 50*time.Millisecond)
	assert.Empty(t, noACLogLinesFor(sink.String(), derivable.ID), "a derivable item must never log reason=no_acceptance_criteria")
}

const waitingStatus = "Both reviewers running. Waiting for them to complete."

func TestTriggerTriage_WaitingForAgents_ContinuationCallSucceeds(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	pool := &fakeHeadlessPool{responses: []string{waitingStatus, validTriageJSON()}}
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	svc.SetHeadlessPool(pool)
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "waiting item", Status: string(domain.BacklogStatusIdea), Priority: 3, RepoPath: t.TempDir(),
		AcceptanceCriteria: `[{"index":0,"text":"x","status":"pending"}]`,
	})
	require.NoError(t, err)

	_, err = svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		u, loadErr := storage.GetBacklogItem(t.Context(), item.ID)
		return loadErr == nil && u.Status == string(domain.BacklogStatusReady)
	}, 30*time.Second, 50*time.Millisecond)
	assert.Equal(t, 2, pool.callCount())
	assert.Contains(t, pool.calls[1].userPrompt, "Do NOT launch any subagents")
}

func TestTriggerTriage_WaitingTwice_RecordsParseErrorAfterTwoCalls(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	pool := &fakeHeadlessPool{responses: []string{waitingStatus, waitingStatus, waitingStatus}}
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	svc.SetHeadlessPool(pool)
	item := newNoAcItem(t, storage)

	_, err := svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		sessions, listErr := storage.ListItemSessions(t.Context(), item.ID)
		return listErr == nil && len(sessions) == 1 && sessions[0].EndReason == "parse_error"
	}, 30*time.Second, 50*time.Millisecond)
	assert.Equal(t, 2, pool.callCount(), "initial call plus exactly one continuation")
	u, err := storage.GetBacklogItem(t.Context(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.BacklogStatusIdea), u.Status)
}

// Wiring: a parse_error at the configured cap must open the orphaned_triage stuck row
// immediately and write end_reason triage_circuit_tripped (not parse_error).
func TestTriggerTriage_ParseErrorAtCap_TripsCircuitImmediately(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	pool := &fakeHeadlessPool{responses: []string{waitingStatus, waitingStatus, waitingStatus}}
	cfg := &config.Config{BacklogCircuitBreaker: config.BacklogCircuitBreakerConfig{TriageParseErrorCap: 1}}
	svc := NewBacklogService(storage, nil, cfg, nil, nil, nil)
	svc.SetHeadlessPool(pool)
	item := newNoAcItem(t, storage)

	_, err := svc.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		sessions, listErr := storage.ListItemSessions(t.Context(), item.ID)
		return listErr == nil && len(sessions) == 1 && sessions[0].EndReason == "triage_circuit_tripped"
	}, 30*time.Second, 50*time.Millisecond)
	// The end reason is written before tripTriageCircuit's MarkStuck, so the row lands slightly later.
	require.Eventually(t, func() bool {
		_, open, stuckErr := storage.OpenStuckState(t.Context(), item.ID, domain.StuckReasonOrphanedTriage)
		return stuckErr == nil && open
	}, 30*time.Second, 50*time.Millisecond, "orphaned_triage stuck row opened at trip time")
}

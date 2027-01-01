package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestReconcileStaleWorkSessions_OrphanSafetyNet(t *testing.T) {
	t.Parallel()
	silentFor := func(d time.Duration) DriverlessProbe {
		return func(string) (time.Time, bool) { return time.Now().Add(-d), true }
	}
	cases := []struct {
		name        string
		progressAgo time.Duration
		probe       DriverlessProbe
		wake        bool
		question    askShape
		flagged     bool
	}{
		{name: "driverless and silent 51m", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), flagged: true},
		{name: "driverless but output 10m ago", progressAgo: 55 * time.Minute, probe: silentFor(10 * time.Minute)},
		{name: "driverless but progress reported 10m ago", progressAgo: 10 * time.Minute, probe: silentFor(51 * time.Minute)},
		{name: "has a driver", progressAgo: 55 * time.Minute, probe: func(string) (time.Time, bool) { return time.Time{}, false }},
		{name: "unwired", progressAgo: 55 * time.Minute},
		{name: "waiting on a scheduled wake", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), wake: true},
		{name: "waiting on an open question", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), question: askedBySession},
		{name: "open RPC question on the session", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), question: rpcOnSession},
		{name: "open RPC question on the item", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), question: rpcOnItem},
		{name: "item question that names no session", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), question: unattributedOnItem, flagged: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			er := storage.Repo
			item := newStaleWorkTestItemWithAge(t, storage, er, tc.progressAgo, "")
			if tc.wake {
				sessions, err := storage.ListItemSessions(ctx, item.ID)
				require.NoError(t, err)
				at := time.Now().Add(time.Hour)
				action, err := domain.NewWakeAction(domain.WakeActionSteerText, "x")
				require.NoError(t, err)
				_, _, err = er.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
					OwnerSessionUUID: sessions[0].SessionUUID,
					Spec:             domain.AtSpec{At: at},
					Action:           action,
					NextFireAt:       &at,
				})
				require.NoError(t, err)
			}
			if tc.question != noQuestion {
				sessions, err := storage.ListItemSessions(ctx, item.ID)
				require.NoError(t, err)
				askQuestion(ctx, t, storage, tc.question, item.ID, sessions[0].SessionUUID)
			}
			listener := NewBacklogLifecycleListener(storage)
			listener.SetDriverlessProbe(tc.probe)
			notifier := &sessiontest.FakeNotifier{}
			listener.SetNotifier(notifier)

			listener.reconcileStaleWorkSessions(ctx, er)
			listener.reconcileStaleWorkSessions(ctx, er) // the resolve pass must keep the row

			open, err := er.FindOpenStuckStates(ctx)
			require.NoError(t, err)
			_, ok := backlogdto.FindOpenStuckStateFor(open, item.ID, domain.StuckReasonStaleWork)
			assert.Equal(t, tc.flagged, ok)
			assert.Empty(t, notifier.Calls, "the early row must not notify, which would start remediation")
		})
	}
}

func TestWorkSessionAwaitsAgent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(ctx context.Context, t *testing.T, storage *session.Storage, itemID, itemSessionID, sessionUUID string)
		want   bool
	}{
		{name: "open work session of an in_progress item", want: true},
		{name: "item in review", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, _ string) {
			id, err := uuid.Parse(itemID)
			require.NoError(t, err)
			require.NoError(t, s.Repo.Client.BacklogItem.UpdateOneID(id).SetStatus(string(domain.BacklogStatusReview)).Exec(ctx))
		}},
		{name: "deliberately stopped", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, _, itemSessionID, _ string) {
			id, err := uuid.Parse(itemSessionID)
			require.NoError(t, err)
			require.NoError(t, s.Repo.Client.ItemSession.UpdateOneID(id).SetEndedAt(time.Now()).SetEndReason(domain.EndReasonKilled).Exec(ctx))
		}},
		{name: "waiting on a wake", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, _, _, sessionUUID string) {
			at := time.Now().Add(time.Hour)
			action, err := domain.NewWakeAction(domain.WakeActionSteerText, "x")
			require.NoError(t, err)
			_, _, err = s.Repo.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
				OwnerSessionUUID: sessionUUID, Spec: domain.AtSpec{At: at}, Action: action, NextFireAt: &at,
			})
			require.NoError(t, err)
		}},
		{name: "waiting on an open question", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, _, _, sessionUUID string) {
			askQuestion(ctx, t, s, askedBySession, "", sessionUUID)
		}},
		{name: "open RPC question on the session", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, sessionUUID string) {
			askQuestion(ctx, t, s, rpcOnSession, itemID, sessionUUID)
		}},
		{name: "open RPC question on the item", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, sessionUUID string) {
			askQuestion(ctx, t, s, rpcOnItem, itemID, sessionUUID)
		}},
		{name: "item question that names no session", want: true, mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, sessionUUID string) {
			askQuestion(ctx, t, s, unattributedOnItem, itemID, sessionUUID)
		}},
		{name: "parked: snoozed rework cap", mutate: snoozed(domain.StuckReasonReworkCap)},
		{name: "parked: snoozed repeated loop", mutate: snoozed(domain.StuckReasonRepeatedLoop)},
		{name: "resolved hold no longer parks", want: true, mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, a, b string) {
			markStuck(domain.StuckReasonReworkCap, "cap", 0)(ctx, t, s, itemID, a, b)
			_, err := s.ResolveStuck(ctx, itemID, domain.StuckReasonReworkCap)
			require.NoError(t, err)
		}},
		{name: "parked: repeated loop", mutate: markStuck(domain.StuckReasonRepeatedLoop, "loop", 0)},
		{name: "parked: repeated noop dispatch", mutate: markStuck(domain.StuckReasonRepeatedNoopDispatch, "noop", 0)},
		{name: "parked: rework cap", mutate: markStuck(domain.StuckReasonReworkCap, "cap", 0)},
		{name: "parked: bounce cap exhausted", mutate: markStuck(domain.StuckReasonBounceCapExhausted, "cap", 0)},
		{name: "parked: oversized scope", mutate: markStuck(domain.StuckReasonOversizedScope, "split", 0)},
		{name: "parked: epic escalation", mutate: markStuck(domain.StuckReasonBlockedByEpicEscalation, "ask", 0)},
		{name: "parked: transition denied", mutate: markStuck(domain.StuckReasonTransitionDenied, domain.FormatTransitionDeniedContext(domain.TransitionDenial{
			Caller: "dequeue", From: string(domain.BacklogStatusInProgress), To: string(domain.BacklogStatusReview), Reason: backlogdto.DeniedOperatorGate,
		}, ""), 0)},
		{name: "parked: autonomous retries exhausted", mutate: markStuck(domain.StuckReasonAutonomousStuck, "gave up", session.MaxRemediationAttempts)},
		{name: "autonomous stuck still retrying", mutate: markStuck(domain.StuckReasonAutonomousStuck, "retrying", 1), want: true},
		{name: "stale work row is not a hold", mutate: markStuck(domain.StuckReasonStaleWork, "quiet", 0), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			item := newStaleWorkTestItemWithAge(t, storage, storage.Repo, time.Minute, "")
			sessions, err := storage.ListItemSessions(ctx, item.ID)
			require.NoError(t, err)
			if tc.mutate != nil {
				tc.mutate(ctx, t, storage, item.ID, sessions[0].ID, sessions[0].SessionUUID)
			}
			assert.Equal(t, tc.want, WorkSessionAwaitsAgent(ctx, storage, sessions[0].SessionUUID))
		})
	}
	t.Run("unknown session", func(t *testing.T) {
		t.Parallel()
		storage, cleanup := createTestStorage(t)
		defer cleanup()
		assert.False(t, WorkSessionAwaitsAgent(context.Background(), storage, "nope"))
	})
}

// askShape is how an open question row is keyed.
type askShape int

const (
	noQuestion         askShape = iota
	askedBySession              // MCP: the asker is recorded
	rpcOnSession                // CreateGuidanceRequest RPC: no asker
	rpcOnItem                   // CreateGuidanceRequest RPC: item scope, session named, no asker
	unattributedOnItem          // platform escalation: item scope, neither asker nor session
)

func askQuestion(ctx context.Context, t *testing.T, s *session.Storage, shape askShape, itemID, sessionUUID string) {
	t.Helper()
	in := domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeSession, SessionUUID: sessionUUID,
		QuestionText: "merge it?", QuestionType: domain.QuestionTypeYesNo,
	}
	switch shape {
	case askedBySession:
		in.AskerSessionUUID = sessionUUID
	case rpcOnItem, unattributedOnItem:
		if shape == unattributedOnItem {
			in.SessionUUID = ""
		}
		id, err := uuid.Parse(itemID)
		require.NoError(t, err)
		in.Scope, in.ItemID = domain.RequestScopeBacklogItem, &id
	}
	_, err := s.CreateGuidanceRequest(ctx, in)
	require.NoError(t, err)
}

// snoozed opens a stuck row for reason and snoozes it.
func snoozed(reason domain.StuckReason) func(context.Context, *testing.T, *session.Storage, string, string, string) {
	return func(ctx context.Context, t *testing.T, s *session.Storage, itemID, a, b string) {
		markStuck(reason, "held", 0)(ctx, t, s, itemID, a, b)
		applied, err := s.SnoozeStuckState(ctx, itemID, reason, time.Now().Add(time.Hour))
		require.NoError(t, err)
		require.True(t, applied)
	}
}

// markStuck opens a stuck row for the item with attempts remediation attempts already spent.
func markStuck(reason domain.StuckReason, detail string, attempts int32) func(context.Context, *testing.T, *session.Storage, string, string, string) {
	return func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, _ string) {
		applied, err := s.MarkStuck(ctx, itemID, reason, domain.BacklogStatusInProgress, detail)
		require.NoError(t, err)
		require.True(t, applied)
		if attempts > 0 {
			_, err = s.RecordRemediationAttempt(ctx, itemID, reason, attempts, nil)
			require.NoError(t, err)
		}
	}
}

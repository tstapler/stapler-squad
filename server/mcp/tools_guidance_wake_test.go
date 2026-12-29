package mcp

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestArmAnswerWake_should_ScheduleOneWakeForTheAsker(t *testing.T) {
	t.Parallel()
	backend := newFakeWakeBackend()
	cfg := &config.Config{FeatureFlags: map[string]bool{config.WakeTriggersFlag: true}}
	h := &peerHelpHandlers{
		flags: wakeFlags{cfg: func() *config.Config { return cfg }},
		deps:  func() *WakeToolDeps { return &WakeToolDeps{Backend: backend} },
		now:   time.Now,
	}
	id := uuid.NewString()

	require.NoError(t, h.armAnswerWake(context.Background(), "asker", id))
	require.Len(t, backend.scheduled, 1)
	assert.Equal(t, "asker", backend.scheduled[0].Owner)
	assert.Equal(t, domain.GuidanceAnsweredSpec{GuidanceRequestID: id}, backend.scheduled[0].Spec)

	backend.live = []*domain.WakeTriggerData{{OwnerSessionUUID: "asker", Spec: domain.GuidanceAnsweredSpec{GuidanceRequestID: id}, Status: domain.WakeStatusPending}}
	require.NoError(t, h.armAnswerWake(context.Background(), "asker", id))
	assert.Len(t, backend.scheduled, 1, "a repeat ask does not arm a second wake")
}

func TestArmAnswerWake_should_Fail_When_WakesAreOff(t *testing.T) {
	t.Parallel()
	backend := newFakeWakeBackend()
	h := &peerHelpHandlers{
		flags: wakeFlags{cfg: func() *config.Config { return &config.Config{} }},
		deps:  func() *WakeToolDeps { return &WakeToolDeps{Backend: backend} },
		now:   time.Now,
	}

	require.Error(t, h.armAnswerWake(context.Background(), "asker", uuid.NewString()))
	assert.Empty(t, backend.scheduled)
}

// An aborted request must not have paged the owner; an armed one pages once.
func TestHumanRequests_should_AnnounceOnlyAfterTheWakeIsArmed(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{mcpkit.ToolRequestHelp, mcpkit.ToolRequestOwnerAction} {
		for name, scheduleErr := range map[string]error{"armed": nil, "refused": wakes.ErrUnavailable} {
			t.Run(tool+"/"+name, func(t *testing.T) {
				t.Parallel()
				r := newToolRig(t)
				sid := uuid.NewString()
				args := map[string]any{"peer": "human", "question": "Ship it?"}
				if tool == mcpkit.ToolRequestOwnerAction {
					args = ownerActionArgs(r.linkedItem(sid))
				}
				var announced []string
				r.storage.SetGuidanceCreatedHook(func(_ context.Context, d *domain.GuidanceRequestData) { announced = append(announced, d.ID) })
				r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error {
					assert.Empty(t, announced, "announced before the wake was armed")
					return scheduleErr
				}

				m := r.call(as(sid), tool, args)

				if scheduleErr != nil {
					assert.Empty(t, announced)
					return
				}
				assert.Equal(t, []string{m["request_id"].(string)}, announced)
			})
		}
	}
}

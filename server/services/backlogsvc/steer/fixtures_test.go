package steer

import (
	"context"
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
)

const activeSessionUUIDPrimary = "active-session-primary"

// newTestHandlers builds handlers over real storage with a steerer reporting program
// for sessionUUID. The respawn-blocked ports resolve the real row; backlogsvc's own
// tests cover the core methods wired to them.
func newTestHandlers(t *testing.T, sessionUUID, program string) (*DeliveryHandlers, *fakeSteerer, *events.EventBus) {
	t.Helper()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(16)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := New(Deps{
		Storage:     storage,
		ShutdownCtx: ctx,
		EventBus:    func() *events.EventBus { return bus },
		ResolveRespawnBlockedActiveLogged: func(ctx context.Context, _, itemID string) {
			_, err := storage.ResolveStuck(ctx, itemID, domain.StuckReasonRespawnBlockedActive)
			if err != nil {
				t.Errorf("ResolveStuck: %v", err)
			}
		},
	})
	steerer := &fakeSteerer{
		programs: map[string]string{sessionUUID: program},
		steerErr: map[string]error{},
	}
	h.SetSessionSteerer(steerer)
	return h, steerer, bus
}

type steerCall struct{ uuid, message string }

// fakeSteerer is a sessionports.SessionSteerer; mu guards the fields a test mutates
// while verdict steering runs.
type fakeSteerer struct {
	mu         sync.Mutex
	programs   map[string]string // uuid -> program; absent = not live
	steerErr   map[string]error
	notReady   map[string]bool
	steerCalls []steerCall
}

func (f *fakeSteerer) SessionProgram(uuid string) (string, bool) {
	p, ok := f.programs[uuid]
	return p, ok
}

func (f *fakeSteerer) IsHiddenSession(string) bool { return false }

func (f *fakeSteerer) IsReadyForSteer(uuid string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.notReady[uuid]
}

func (f *fakeSteerer) SteerActiveSession(_ context.Context, uuid, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steerCalls = append(f.steerCalls, steerCall{uuid: uuid, message: message})
	return f.steerErr[uuid]
}

func (f *fakeSteerer) SteerSessionGuarded(ctx context.Context, uuid, _, message string) (access.SteerOutcome, error) {
	if err := f.SteerActiveSession(ctx, uuid, message); err != nil {
		return access.SteerFailed, err
	}
	return access.SteerDelivered, nil
}

func (f *fakeSteerer) calls() []steerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]steerCall(nil), f.steerCalls...)
}

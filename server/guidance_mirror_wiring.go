package server

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/deliverygate"
	"github.com/tstapler/stapler-squad/server/services"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

// failInterruptedGuidanceDeliveries fails the keystroke answers a dead process left
// pending. No attempt survives a restart, so it runs once at boot, before anything
// can start one, and needs only the guidance rows.
func failInterruptedGuidanceDeliveries(deps *ServerDependencies) {
	if deps.Storage == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	guidance.FailInterruptedDeliveries(ctx, deps.Storage)
}

// newGuidanceRequestService builds the guidance RPC service. deps.Storage must be non-nil.
func newGuidanceRequestService(deps *ServerDependencies) *guidance.GuidanceRequestService {
	// deps.BacklogService is passed only when non-nil: a nil *BacklogService
	// boxed into the TriageRespawner interface would be a non-nil interface
	// wrapping a nil pointer, defeating GuidanceRequestService's own
	// triageRespawner == nil guard and panicking on first use.
	var triageRespawner guidance.TriageRespawner
	if deps.BacklogService != nil {
		triageRespawner = deps.BacklogService
	}
	svc := guidance.NewGuidanceRequestService(deps.Storage, &notify.EventBusNotifier{Bus: deps.EventBus}, triageRespawner)
	if deps.BacklogService != nil {
		svc.SetWaiverResumer(deps.BacklogService.ResumeAfterOwnerWaiver)
		svc.SetAskBacklog(deps.BacklogService)
	}
	svc.SetEffectsGate(func() bool { return config.AskOwner(config.AskOwnerStageEffects) })
	return svc
}

// wireGuidanceMirror gives the approval handler its durable hook-question mirror
// and runs the session reaper on the server's background group, so Shutdown
// joins it once serverCtx is cancelled.
func wireGuidanceMirror(h *approvals.ApprovalHandler, deps *ServerDependencies, serverCtx context.Context, goBackground func(func())) {
	if deps.Storage == nil || deps.EventBus == nil || deps.SessionService == nil {
		return
	}
	count := func(name string) func(string) {
		gate := deps.SessionService.DeliveryGate()
		if gate == nil {
			return nil
		}
		return func(reason string) { gate.Metrics().Add(name, reason) }
	}
	cleared := count(deliverygate.CounterGuidanceMirrorCleared)
	mirror := questionkit.NewGuidanceHookMirror(deps.Storage, deps.SessionService.PendingQuestions(),
		count(deliverygate.CounterGuidanceMirrorFailed), cleared, services.AskUserQuestionRenderGate(deps.SessionService.InjectedFlagRegistry()))
	h.SetGuidanceMirror(mirror)
	deps.SessionService.SetGuidanceMirror(mirror)
	reaper := guidance.NewGuidanceSessionReaper(deps.Storage, storageSessionEnds{storage: deps.Storage}, mirror, cleared)
	goBackground(func() { reaper.Run(serverCtx, deps.EventBus) })
	sampler := questionkit.NewDialogGoneSampler(deps.Storage, deps.SessionService.PaneCapture, mirror, nil)
	goBackground(func() { sampler.Run(serverCtx) })
	closer := guidance.NewStaleRequestCloser(deps.Storage, deps.SessionService.PaneCapture, mirror, cleared)
	closer.SetCardRetirer(notifyactions.NewNotificationResolver(deps.SessionService.GetNotificationStore()).ResolveGuidanceNotifications)
	goBackground(func() { closer.Run(serverCtx, deps.EventBus) })
}

// storageSessionEnds answers the reaper's session questions from stored instances.
type storageSessionEnds struct{ storage *session.Storage }

func (s storageSessionEnds) find(match func(domain.InstanceData) bool) (domain.InstanceData, bool, bool) {
	instances, err := s.storage.ListInstanceData()
	if err != nil {
		log.Warn("[GuidanceReaper] list instances failed", "err", err)
		return domain.InstanceData{}, false, false
	}
	for _, d := range instances {
		if match(d) {
			return d, true, true
		}
	}
	return domain.InstanceData{}, false, true
}

// ResolveUUID maps a UUID or title to a UUID. A deleted session is no longer
// stored, so an id that is not a title is returned as given.
func (s storageSessionEnds) ResolveUUID(id string) string {
	if d, ok, _ := s.find(func(d domain.InstanceData) bool { return d.UUID == id }); ok {
		return d.UUID
	}
	if d, ok, _ := s.find(func(d domain.InstanceData) bool { return d.Title == id }); ok {
		return d.UUID
	}
	return id
}

// Ended reports archived, stopped or missing. A storage error is not "ended".
func (s storageSessionEnds) Ended(sessionUUID string) bool {
	d, ok, listed := s.find(func(d domain.InstanceData) bool { return d.UUID == sessionUUID })
	if !listed {
		return false
	}
	return !ok || d.ArchivedAt != nil || d.Status == domain.Stopped
}

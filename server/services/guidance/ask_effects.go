package guidance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// AskBacklog is the part of *backlogsvc.BacklogService that applies ask effects, so an answer
// goes through the same checks and dispatch as the button in the UI.
type AskBacklog interface {
	ApprovePlan(context.Context, *connect.Request[sessionv1.ApprovePlanRequest]) (*connect.Response[sessionv1.ApprovePlanResponse], error)
	RejectPlan(context.Context, *connect.Request[sessionv1.RejectPlanRequest]) (*connect.Response[sessionv1.RejectPlanResponse], error)
	ArchiveBacklogItem(context.Context, *connect.Request[sessionv1.ArchiveBacklogItemRequest]) (*connect.Response[sessionv1.ArchiveBacklogItemResponse], error)
	SpawnSessionFromItem(context.Context, *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error)
}

// SetAskBacklog installs the service that applies plan and disposition answers.
func (s *GuidanceRequestService) SetAskBacklog(b AskBacklog) { s.askBacklog.Store(&b) }

// SetEffectsGate installs the live switch for applying answers (ask_owner stage:effects).
// Without one, every effect is refused.
func (s *GuidanceRequestService) SetEffectsGate(on func() bool) { s.effectsGate.Store(&on) }

func (s *GuidanceRequestService) effectsOn() bool {
	on := s.effectsGate.Load()
	return on != nil && (*on)()
}

const askAgain = "; ask me again"

// errEffectLater leaves an effect pending for the next start instead of refusing it.
var errEffectLater = errors.New("effect not attempted")

// FinishPendingAskEffects applies the effects a dead process stored but did not apply. It
// runs once at start. Only SubmitAsk stores a pending effect, after its owner check, so the
// owner's decision is replayed with the owner's authority.
func (s *GuidanceRequestService) FinishPendingAskEffects(ctx context.Context) {
	rows, err := s.storage.ListAsksWithPendingEffects(ctx)
	if err != nil {
		log.Warn("[GuidanceRequest] could not list pending ask effects", "err", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		id, err := uuid.Parse(row.ID)
		if err != nil {
			continue
		}
		s.applyAskEffects(middleware.ContextWithOwnerSession(ctx), id)
		data, spec, err := s.loadAsk(ctx, id)
		if err != nil {
			log.Warn("[GuidanceRequest] could not reread ask after its effects", "id", row.ID, "err", err)
			continue
		}
		s.afterAskAnswered(ctx, data, spec)
	}
}

// askRun is one pass over the pending effects of one answered ask.
type askRun struct {
	data    *domain.GuidanceRequestData
	spec    domain.AskSpec
	answers []domain.AskAnswer
	effects []domain.AskEffectResult
}

// applyAskEffects applies every pending effect of request id and records each result as soon
// as it is known. A disposition runs last: closing or retrying ends what the others act on.
func (s *GuidanceRequestService) applyAskEffects(ctx context.Context, id uuid.UUID) {
	lock, _ := s.applying.LoadOrStore(id, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	run, err := s.loadAskRun(ctx, id)
	if err != nil {
		log.Warn("[GuidanceRequest] could not load ask effects", "id", id, "err", err)
		return
	}
	order := make([]int, 0, len(run.spec.Questions))
	for i := range run.spec.Questions {
		order = append(order, i)
	}
	isDisposition := func(i int) int {
		if run.spec.Questions[i].Kind == domain.AskKindItemDisposition {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, b int) int { return isDisposition(a) - isDisposition(b) })

	var refused []string
	waived, disposed := false, false
	for _, i := range order {
		if run.effects[i].Status != domain.AskEffectPending {
			continue
		}
		q := run.spec.Questions[i]
		err := s.applyAskEffect(ctx, run, i)
		if errors.Is(err, errEffectLater) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			log.Warn("[GuidanceRequest] ask effect left pending", "id", id, "question", q.ID, "err", err)
			continue
		}
		run.effects[i].Status = domain.AskEffectApplied
		if err != nil {
			run.effects[i].Status, run.effects[i].Reason = domain.AskEffectRefused, effectReason(err)
			refused = append(refused, fmt.Sprintf("question %d: %s", i+1, run.effects[i].Reason))
		} else {
			choice := run.answers[i].Choices[0]
			waived = waived || choice == domain.ChoiceWaive
			disposed = disposed || q.Kind == domain.AskKindItemDisposition
		}
		if err := s.storeAskEffects(ctx, id, run); err != nil {
			log.Warn("[GuidanceRequest] could not record ask effect", "id", id, "question", q.ID, "err", err)
			return
		}
	}
	s.reportRefused(ctx, run.data, refused)
	// A retry already started work and a close ended it; otherwise a waiver may unblock the item.
	if waived && !disposed {
		if fn := s.waiverResumer.Load(); fn != nil && *fn != nil {
			(*fn)(context.WithoutCancel(ctx), run.spec.ItemID)
		}
	}
}

func (s *GuidanceRequestService) loadAskRun(ctx context.Context, id uuid.UUID) (askRun, error) {
	data, spec, err := s.loadAsk(ctx, id)
	if err != nil {
		return askRun{}, err
	}
	run := askRun{data: data, spec: spec}
	decodeAskColumn(data.ID, "ask_answers_json", data.AskAnswersJSON, &run.answers)
	decodeAskColumn(data.ID, "ask_effects_json", data.AskEffectsJSON, &run.effects)
	if len(run.answers) != len(spec.Questions) || len(run.effects) != len(spec.Questions) {
		return askRun{}, fmt.Errorf("stored answers or effects do not match the %d questions", len(spec.Questions))
	}
	return run, nil
}

func (s *GuidanceRequestService) storeAskEffects(ctx context.Context, id uuid.UUID, run askRun) error {
	stored, err := s.storage.SetAskEffects(ctx, id, run.data.AskEffectsJSON, run.effects)
	if err != nil {
		return err
	}
	if !stored {
		return errors.New("the effect list changed under this pass")
	}
	current, err := s.storage.GetGuidanceRequest(ctx, id)
	if err != nil {
		return err
	}
	run.data.AskEffectsJSON = current.AskEffectsJSON
	return nil
}

func (s *GuidanceRequestService) reportRefused(ctx context.Context, data *domain.GuidanceRequestData, refused []string) {
	if len(refused) == 0 || data.ItemID == nil {
		return
	}
	itemID := data.ItemID.String()
	reason := strings.Join(refused, "; ")
	s.note(ctx, itemID, fmt.Sprintf("Owner answer was not applied: %s (request %s)", reason, data.ID))
	if s.notifier != nil {
		s.notifier.Notify(itemID, "Part of your answer was not applied", truncateForNotification(reason),
			int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED), true, true)
	}
}

func effectReason(err error) string {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr.Message()
	}
	return err.Error()
}

// applyAskEffect re-checks the target of question i and applies the chosen effect. It returns
// nil when the outcome the owner chose holds, including when an earlier pass already did it.
func (s *GuidanceRequestService) applyAskEffect(ctx context.Context, run askRun, i int) error {
	if !s.effectsOn() {
		return errors.New("applying answers is switched off (ask_owner stage:effects)" + askAgain)
	}
	q, choice := run.spec.Questions[i], run.answers[i].Choices[0]
	if q.Target == nil {
		return errors.New("the question has no target" + askAgain)
	}
	item, err := s.storage.GetBacklogItem(ctx, q.Target.ItemID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return errors.New("the item no longer exists")
	case err != nil:
		return fmt.Errorf("%w: load item: %w", errEffectLater, err)
	}
	switch q.Kind {
	case domain.AskKindWaiveCriterion:
		return s.applyCriterionChoice(ctx, run.data.ID, item, *q.Target, choice)
	case domain.AskKindPlanReview:
		return s.applyPlanChoice(ctx, item, *q.Target, choice, strings.TrimSpace(run.answers[i].Comment))
	case domain.AskKindItemDisposition:
		return s.applyDisposition(ctx, run.data, item, *q.Target, choice)
	default:
		return fmt.Errorf("kind %s has no effect", q.Kind)
	}
}

func openItemError(item *backlogdto.BacklogItemData) error {
	if item.ArchivedAt != nil || item.Status == string(domain.BacklogStatusDone) || item.Status == string(domain.BacklogStatusArchived) {
		return fmt.Errorf("the item is %s", item.Status)
	}
	return nil
}

func (s *GuidanceRequestService) applyCriterionChoice(ctx context.Context, requestID string, item *backlogdto.BacklogItemData, target domain.AskTarget, choice string) error {
	criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	if err != nil {
		return fmt.Errorf("read criteria: %w", err)
	}
	pos := domain.AcPosition(criteria, *target.Criterion)
	if pos < 0 || target.Stale(domain.CriterionTextHash(criteria[pos].Text)) {
		return errors.New("the criterion changed since the question" + askAgain)
	}
	if choice == domain.ChoiceWaive && criteria[pos].Status == domain.AcStatusWaived {
		return nil
	}
	if err := openItemError(item); err != nil {
		return err
	}
	if choice == domain.ChoiceKeep {
		return s.storage.KeepAcCriterion(ctx, item.ID, *target.Criterion, target.Hash)
	}
	actor := domain.AcActor{Class: domain.AcActorSystem, Source: "ask_owner_answer"}
	return s.storage.WaiveAcCriterion(domain.WithAcActor(ctx, actor), item.ID, *target.Criterion,
		"owner chose Waive on ask "+requestID)
}

func (s *GuidanceRequestService) applyPlanChoice(ctx context.Context, item *backlogdto.BacklogItemData, target domain.AskTarget, choice, comment string) error {
	if item.PlanArtifactsPath == "" {
		return errors.New("the item has no plan any more" + askAgain)
	}
	hash, err := domain.PlanContentHash(os.DirFS(item.PlanArtifactsPath))
	if err != nil || target.Stale(hash) {
		return errors.New("the plan changed since the question" + askAgain)
	}
	switch {
	case choice == domain.ChoiceApprove && item.PlanApproved:
		return nil
	case choice == domain.ChoiceRevise && !item.PlanApproved && item.PlanRejectionReason == comment:
		return nil
	}
	if err := openItemError(item); err != nil {
		return err
	}
	backlog := s.askBacklog.Load()
	if backlog == nil {
		return fmt.Errorf("%w: no backlog service", errEffectLater)
	}
	if choice == domain.ChoiceApprove {
		_, err = (*backlog).ApprovePlan(ctx, connect.NewRequest(&sessionv1.ApprovePlanRequest{ItemId: item.ID}))
	} else {
		_, err = (*backlog).RejectPlan(ctx, connect.NewRequest(&sessionv1.RejectPlanRequest{ItemId: item.ID, Reason: comment}))
	}
	return err
}

func (s *GuidanceRequestService) applyDisposition(ctx context.Context, data *domain.GuidanceRequestData, item *backlogdto.BacklogItemData, target domain.AskTarget, choice string) error {
	done, err := s.dispositionHolds(ctx, data, item, choice)
	if err != nil || done {
		return err
	}
	if target.Stale(domain.ItemStatusHash(item.Status)) {
		return fmt.Errorf("the item is now %s%s", item.Status, askAgain)
	}
	backlog := s.askBacklog.Load()
	if backlog == nil {
		return fmt.Errorf("%w: no backlog service", errEffectLater)
	}
	if choice == domain.ChoiceClose {
		_, err = (*backlog).ArchiveBacklogItem(ctx, connect.NewRequest(&sessionv1.ArchiveBacklogItemRequest{ItemId: item.ID}))
		return err
	}
	// Force stops a stuck work or review session before starting the new one.
	_, err = (*backlog).SpawnSessionFromItem(ctx, connect.NewRequest(&sessionv1.SpawnSessionFromItemRequest{ItemId: item.ID, Force: true}))
	return err
}

// dispositionHolds reports that a close or retry already happened. Without it a replay after a
// crash would stop the session the first pass started.
func (s *GuidanceRequestService) dispositionHolds(ctx context.Context, data *domain.GuidanceRequestData, item *backlogdto.BacklogItemData, choice string) (bool, error) {
	if choice == domain.ChoiceClose {
		return item.ArchivedAt != nil || item.Status == string(domain.BacklogStatusArchived), nil
	}
	if item.Status == string(domain.BacklogStatusQueued) {
		return true, nil
	}
	sessions, err := s.storage.ListItemSessions(ctx, item.ID)
	if err != nil {
		return false, fmt.Errorf("%w: list sessions: %w", errEffectLater, err)
	}
	for _, is := range sessions {
		if is.Role == domain.SessionRoleWork && data.AnsweredAt != nil && is.CreatedAt.After(*data.AnsweredAt) {
			return true, nil
		}
	}
	return false, nil
}

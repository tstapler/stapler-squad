package backlogsvc

// Epic decomposition: an epic item is decomposed by a planner (triage-role) session into a DAG of
// child items. This file holds the service rules around it: normalizing epic and child items at
// creation, holding children back at dispatch (concurrency cap, file overlap, escalation pause),
// validating the finished plan, re-planning, and escalating to the owner. The pure rules live in
// session/epicplan.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlogstore"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/pipelinemode"
	"github.com/tstapler/stapler-squad/session/tokens"
)

// epicEscalationPrefix starts every escalation question so a pending one is recognizable: it
// pauses the epic's dispatch and coalesces repeated escalations.
const epicEscalationPrefix = "[Epic escalation] "

// defaultEpicE2ECommand is the integration check used when the epic names no "e2e:" criterion.
const defaultEpicE2ECommand = "verify every acceptance criterion of the epic end to end across all of its children"

var (
	// ErrEpicPlanInvalid wraps a plan rule violation the planner session must fix.
	ErrEpicPlanInvalid = errors.New("epic plan is invalid")
	// ErrNotEpic is returned when an epic operation targets a plain item.
	ErrNotEpic = errors.New("item is not an epic")
)

// EpicPlanOutcome reports what CompleteEpicPlanning did.
type EpicPlanOutcome struct {
	IntegrationChildID string
	ChildCount         int
}

// NormalizeEpicItem applies the epic rules to an item about to be created: an epic is routed to
// the epic_planner pipeline stage; a child (parent_id, or discovered_from a child) is validated
// against its epic and made auto-dispatchable. Plain items pass through unchanged.
func (s *BacklogService) NormalizeEpicItem(ctx context.Context, data *backlogdto.BacklogItemData) error {
	if data.ItemType != "" && data.ItemType != epicplan.ItemTypeEpic {
		return fmt.Errorf("unknown item_type %q", data.ItemType)
	}
	if err := s.inheritParentFromDiscovery(ctx, data); err != nil {
		return err
	}
	if data.ItemType == epicplan.ItemTypeEpic {
		if data.ParentID != "" {
			return errors.New("an epic cannot be a child of another epic")
		}
		data.PipelineMode = pipelinemode.EpicPlannerPipelineModeSlug
		data.PlanVersion = 1
		data.ItemSubtype = ""
		data.EpicConcurrencyCap = clampEpicCap(data.EpicConcurrencyCap)
		return nil
	}
	if data.ParentID == "" {
		if data.ItemSubtype != "" {
			return errors.New("item_subtype requires parent_id")
		}
		return nil
	}
	return s.normalizeEpicChild(ctx, data)
}

func clampEpicCap(capacity int) int {
	if capacity <= 0 {
		return 0
	}
	return epicplan.CapOrDefault(capacity)
}

// inheritParentFromDiscovery puts a discovered-from item under the same epic as its source.
func (s *BacklogService) inheritParentFromDiscovery(ctx context.Context, data *backlogdto.BacklogItemData) error {
	if data.DiscoveredFromItemID == "" {
		return nil
	}
	source, err := s.storage.GetBacklogItem(ctx, data.DiscoveredFromItemID)
	if err != nil {
		return fmt.Errorf("discovered_from_item_id %s: %w", data.DiscoveredFromItemID, err)
	}
	if source.ParentID == "" {
		return fmt.Errorf("discovered_from_item_id %s is not an epic child", data.DiscoveredFromItemID)
	}
	if data.ParentID == "" {
		data.ParentID = source.ParentID
	}
	if data.ParentID != source.ParentID {
		return fmt.Errorf("discovered_from_item_id %s belongs to a different epic than parent_id %s", data.DiscoveredFromItemID, data.ParentID)
	}
	return nil
}

func (s *BacklogService) normalizeEpicChild(ctx context.Context, data *backlogdto.BacklogItemData) error {
	parent, err := s.storage.GetBacklogItem(ctx, data.ParentID)
	if err != nil {
		return fmt.Errorf("parent_id %s: %w", data.ParentID, err)
	}
	if parent.ItemType != epicplan.ItemTypeEpic {
		return fmt.Errorf("parent_id %s: %w", data.ParentID, ErrNotEpic)
	}
	if err := epicplan.ValidateSubtype(data.ItemSubtype); err != nil {
		return err
	}
	if data.ItemSubtype == epicplan.SubtypeIntegration {
		return errors.New("integration children are created automatically after planning")
	}
	siblings, err := s.storage.Repo.ListEpicChildren(ctx, parent.ID)
	if err != nil {
		return fmt.Errorf("count children of epic %s: %w", parent.ID, err)
	}
	if n := countPlanChildren(siblings); n >= epicplan.MaxChildren {
		return fmt.Errorf("%w: epic %s already has %d (max %d)", epicplan.ErrTooManyChildren, parent.ID, n, epicplan.MaxChildren)
	}
	data.FileBoundaries = epicplan.NormalizeBoundaries(data.FileBoundaries)
	data.RepoPath = parent.RepoPath // a child always runs in its epic's repository
	if data.BaseBranch == "" {
		data.BaseBranch = parent.BaseBranch
	}
	if data.Priority == 0 {
		data.Priority = parent.Priority
	}
	data.SkipPlanning = true
	data.AutoSpawnSession = true
	return nil
}

func countPlanChildren(children []backlogdto.BacklogItemData) int {
	n := 0
	for _, c := range children {
		if !c.IsIntegrationChild {
			n++
		}
	}
	return n
}

// AfterEpicItemCreated runs the epic hooks once an item exists: a child that discovered new work
// triggers a re-plan of its epic.
func (s *BacklogService) AfterEpicItemCreated(ctx context.Context, created *backlogdto.BacklogItemData) {
	if created == nil || created.DiscoveredFromItemID == "" || created.ParentID == "" {
		return
	}
	reason := fmt.Sprintf("child %s discovered new work: %q", created.DiscoveredFromItemID, created.Title)
	if err := s.TriggerReplan(ctx, created.ParentID, reason, []string{created.ID}); err != nil {
		log.Warn("[Epic] re-plan after discovered_from failed", "epic", created.ParentID, "child", created.ID, "error", err)
	}
}

// --- Dispatch holds ---

// epicHold is why an epic child must wait this sweep.
type epicHold struct {
	reason  domain.StuckReason
	message string
}

// epicSweepEntry is what one dequeue sweep learned about an epic: the epic itself (nil when it
// could not be loaded) and the epic-wide hold, so the escalation, planner and token-budget
// lookups run once per epic rather than once per candidate child.
type epicSweepEntry struct {
	epic *backlogdto.BacklogItemData
	hold *epicHold
}

// epicSweepCache memoizes epic lookups within one dequeue sweep.
type epicSweepCache map[string]*epicSweepEntry

// epicDispatchHold decides whether a dequeue candidate must wait on its epic. It returns nil when
// the item is not an epic child or may dispatch.
func (s *BacklogService) epicDispatchHold(ctx context.Context, item *backlogdto.BacklogItemData, cache epicSweepCache) *epicHold {
	if item.ParentID == "" {
		return nil
	}
	entry, ok := cache[item.ParentID]
	if !ok {
		entry = &epicSweepEntry{}
		cache[item.ParentID] = entry
		loaded, err := s.storage.GetBacklogItem(ctx, item.ParentID)
		if err != nil {
			log.Warn("[Epic] cannot load epic for dispatch hold; dispatching without epic limits", "item", item.ID, "epic", item.ParentID, "error", err)
		} else {
			entry.epic = loaded
			entry.hold = s.epicWideHold(ctx, loaded)
		}
	}
	if entry.epic == nil {
		return nil
	}
	if entry.hold != nil {
		return entry.hold
	}
	return s.epicLimitHold(ctx, item, entry.epic)
}

// epicWideHold is the hold that applies to every child of the epic.
func (s *BacklogService) epicWideHold(ctx context.Context, epic *backlogdto.BacklogItemData) *epicHold {
	if s.epicEscalationPending(ctx, epic.ID) {
		return &epicHold{domain.StuckReasonBlockedByEpicEscalation, "the epic has an open escalation; answer it to resume dispatch"}
	}
	if _, validating := s.epicValidating.Load(epic.ID); validating || s.IsTriageLive(epic.ID) {
		return &epicHold{domain.StuckReasonBlockedByEpicEscalation, "the epic planner is still decomposing the epic"}
	}
	if s.epicBudgetExceeded(ctx, epic) {
		return &epicHold{domain.StuckReasonBlockedByEpicEscalation, "the epic exceeded its token budget"}
	}
	return nil
}

func (s *BacklogService) epicLimitHold(ctx context.Context, item, epic *backlogdto.BacklogItemData) *epicHold {
	inProgress, err := s.storage.Repo.CountEpicChildrenInProgress(ctx, epic.ID)
	if err != nil {
		log.Warn("[Epic] cannot count in-progress children; holding child this sweep", "epic", epic.ID, "error", err)
		return &epicHold{domain.StuckReasonBlockedByEpicCap, "could not verify the epic's concurrency cap"}
	}
	if cap := epicplan.CapOrDefault(epic.EpicConcurrencyCap); inProgress >= cap {
		return &epicHold{domain.StuckReasonBlockedByEpicCap, fmt.Sprintf("the epic already has %d/%d children in progress", inProgress, cap)}
	}
	if len(item.FileBoundaries) == 0 {
		return nil
	}
	siblings, err := s.storage.Repo.ListEpicActiveSiblings(ctx, epic.ID, item.ID)
	if err != nil {
		log.Warn("[Epic] cannot list active siblings; holding child this sweep", "epic", epic.ID, "error", err)
		return &epicHold{domain.StuckReasonBlockedByFileOverlap, "could not verify file overlap with in-flight siblings"}
	}
	for _, sib := range siblings {
		if hits := epicplan.OverlappingBoundaries(item.FileBoundaries, sib.FileBoundaries); len(hits) > 0 {
			return &epicHold{domain.StuckReasonBlockedByFileOverlap, fmt.Sprintf("file boundaries overlap in-flight sibling %q: %s", sib.Title, quotedList(hits))}
		}
	}
	return nil
}

// holdEpicChild records the hold as a durable stuck row so the item detail view explains it.
func (s *BacklogService) holdEpicChild(ctx context.Context, item *backlogdto.BacklogItemData, hold *epicHold) {
	for _, other := range []domain.StuckReason{domain.StuckReasonBlockedByEpicCap, domain.StuckReasonBlockedByFileOverlap, domain.StuckReasonBlockedByEpicEscalation} {
		if other != hold.reason {
			if _, err := s.storage.ResolveStuck(ctx, item.ID, other); err != nil {
				log.Warn("[Epic] ResolveStuck failed", "item", item.ID, "reason", other, "error", err)
			}
		}
	}
	if _, err := s.storage.MarkStuck(ctx, item.ID, hold.reason, domain.BacklogStatus(item.Status), hold.message); err != nil {
		log.Warn("[Epic] MarkStuck failed", "item", item.ID, "reason", hold.reason, "error", err)
	}
}

// clearEpicHolds resolves every epic hold row on an item that has just been dispatched.
func (s *BacklogService) clearEpicHolds(ctx context.Context, itemID string) {
	for _, reason := range []domain.StuckReason{
		domain.StuckReasonBlockedByEpicCap, domain.StuckReasonBlockedByFileOverlap, domain.StuckReasonBlockedByEpicEscalation,
	} {
		if _, err := s.storage.ResolveStuck(ctx, itemID, reason); err != nil {
			log.Warn("[Epic] ResolveStuck failed", "item", itemID, "reason", reason, "error", err)
		}
	}
}

// --- Plan completion ---

// CompleteEpicPlanning runs when the planner session submits its result. It validates the
// decomposition (contract and tracer-bullet first, no cycles) and creates the integration child.
// A violation the planner can fix returns ErrEpicPlanInvalid; a dependency cycle also escalates
// to the owner.
func (s *BacklogService) CompleteEpicPlanning(ctx context.Context, epicID string) (*EpicPlanOutcome, error) {
	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil {
		return nil, fmt.Errorf("load epic: %w", err)
	}
	if epic.ItemType != epicplan.ItemTypeEpic {
		return nil, ErrNotEpic
	}
	children, err := s.storage.Repo.ListEpicChildren(ctx, epic.ID)
	if err != nil {
		return nil, err
	}
	planChildren, siblingIDs, err := s.planChildren(ctx, children)
	if err != nil {
		return nil, err
	}
	if err := epicplan.ValidatePlan(planChildren); err != nil {
		var cycle *epicplan.CycleError
		if errors.As(err, &cycle) {
			s.escalateEpic(ctx, epic, "dependency cycle", fmt.Sprintf("The plan has a dependency cycle among: %s. How should it be resolved?", strings.Join(cycle.Members, ", ")))
		}
		return nil, fmt.Errorf("%w: %v", ErrEpicPlanInvalid, err)
	}
	integration, err := s.ensureEpicIntegrationChild(ctx, epic, siblingIDs)
	if err != nil {
		return nil, err
	}
	return &EpicPlanOutcome{IntegrationChildID: integration.ID, ChildCount: len(siblingIDs)}, nil
}

// planChildren converts the epic's non-integration children into planner-visible nodes.
func (s *BacklogService) planChildren(ctx context.Context, children []backlogdto.BacklogItemData) ([]epicplan.Child, []string, error) {
	var out []epicplan.Child
	var ids []string
	for _, c := range children {
		if c.IsIntegrationChild {
			continue
		}
		blockedBy, _, err := s.storage.ListBacklogItemDependencies(ctx, c.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("list dependencies of %s: %w", c.ID, err)
		}
		deps := make([]string, len(blockedBy))
		for i, b := range blockedBy {
			deps[i] = b.ItemID
		}
		out = append(out, epicplan.Child{ID: c.ID, Subtype: c.ItemSubtype, DependsOn: deps})
		ids = append(ids, c.ID)
	}
	return out, ids, nil
}

// ensureEpicIntegrationChild creates the integration child once and, on a re-plan, makes it wait
// on children added since.
func (s *BacklogService) ensureEpicIntegrationChild(ctx context.Context, epic *backlogdto.BacklogItemData, siblingIDs []string) (*backlogdto.BacklogItemData, error) {
	cmd := backlogstore.ExtractE2ECommand(string(epic.AcceptanceCriteria), s.doneCommandTemplate(ctx, epic.PipelineMode))
	if cmd == "" {
		cmd = defaultEpicE2ECommand
	}
	child, _, err := s.storage.Repo.CreateIntegrationChild(ctx, epic.ID, siblingIDs, cmd)
	if err != nil {
		return nil, fmt.Errorf("create integration child: %w", err)
	}
	for _, sib := range siblingIDs {
		edge := backlogdto.BacklogItemDependencyEdge{BlockerID: sib, BlockedID: child.ID}
		if err := s.storage.AddBacklogItemDependency(ctx, edge); err != nil {
			return nil, fmt.Errorf("link integration child %s to sibling %s: %w", child.ID, sib, err)
		}
	}
	return child, nil
}

// --- Re-plan ---

// TriggerReplan bumps the epic's plan_version, appends a plan_log entry and spawns a new planner
// session. Re-plans of one epic are serialized; past epicplan.MaxPlanVersion it escalates to the
// owner instead.
func (s *BacklogService) TriggerReplan(ctx context.Context, epicID, reason string, changedChildren []string) error {
	epic, err := s.recordEpicReplan(ctx, epicID, reason, changedChildren)
	if err != nil || epic == nil {
		return err
	}
	// Outside the epic lock: respawning a planner is slow, and RecordReplan's compare-and-swap
	// already made this re-plan the single winner of its version.
	return s.respawnEpicPlanner(ctx, epic)
}

// recordEpicReplan books a re-plan under the epic lock. It returns the epic to respawn a planner
// for, or nil when nothing needs respawning (finished epic, limit escalation, lost the race).
func (s *BacklogService) recordEpicReplan(ctx context.Context, epicID, reason string, changedChildren []string) (*backlogdto.BacklogItemData, error) {
	mu := s.epicLock(epicID)
	mu.Lock()
	defer mu.Unlock()

	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil {
		return nil, fmt.Errorf("load epic: %w", err)
	}
	if epic.ItemType != epicplan.ItemTypeEpic {
		return nil, ErrNotEpic
	}
	if st := domain.BacklogStatus(epic.Status); st == domain.BacklogStatusDone || st == domain.BacklogStatusArchived {
		s.evictEpicLock(epicID)
		return nil, nil //nolint:nilnil // nil epic means nothing to respawn: a finished epic is not re-planned
	}
	if epic.PlanVersion >= epicplan.MaxPlanVersion {
		s.escalateEpicLocked(ctx, epic, "re-plan limit", fmt.Sprintf("The plan has been revised %d times (latest trigger: %s). Continue, or stop and rethink the epic?", epic.PlanVersion, reason))
		return nil, nil //nolint:nilnil // nil epic means nothing to respawn: the owner decides after the escalation
	}
	logJSON, err := epicplan.AppendLog(epic.PlanLog, epicplan.LogEntry{
		Version: epic.PlanVersion + 1, Reason: reason, ChangedChildren: changedChildren, Timestamp: time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}
	_, won, err := s.storage.Repo.RecordReplan(ctx, epic.ID, epic.PlanVersion, logJSON)
	if err != nil || !won {
		return nil, err // !won: a concurrent re-plan already took this version
	}
	return epic, nil
}

// evictEpicLock drops the lock of an epic that can no longer be re-planned or escalated, so
// epicLocks does not grow for the life of the process. A holder keeps its pointer; a later caller
// simply gets a fresh mutex, and RecordReplan's compare-and-swap still serializes the write.
func (s *BacklogService) evictEpicLock(epicID string) {
	s.epicLocks.Delete(epicID)
}

func (s *BacklogService) epicLock(epicID string) *sync.Mutex {
	mu, _ := s.epicLocks.LoadOrStore(epicID, new(sync.Mutex))
	return mu.(*sync.Mutex)
}

// respawnEpicPlanner starts a fresh planner session; the prompt carries the new plan_version and
// the children's current state (epicPromptSuffix). TriggerTriage itself moves a ready epic back
// to idea and refuses while a planner is already running, which is fine: that planner re-reads
// the epic state on its next call.
func (s *BacklogService) respawnEpicPlanner(ctx context.Context, epic *backlogdto.BacklogItemData) error {
	if !s.HeadlessAvailable() {
		return nil
	}
	_, err := s.TriggerTriage(ctx, connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: epic.ID}))
	if err != nil && connect.CodeOf(err) != connect.CodeAlreadyExists {
		return fmt.Errorf("respawn epic planner: %w", err)
	}
	return nil
}

// --- Needs split ---

// maybeFlagNeedsSplit marks an epic child that has failed review epicplan.DefaultSplitThreshold
// times and re-plans its epic around it. failedRounds is the number of failed review rounds so far.
func (s *BacklogService) maybeFlagNeedsSplit(ctx context.Context, item *backlogdto.BacklogItemData, failedRounds int) {
	if item.ParentID == "" || item.IsIntegrationChild || !epicplan.ShouldSplit(failedRounds, 0) {
		return
	}
	changed, err := s.storage.Repo.SetNeedsSplit(ctx, item.ID, true)
	if err != nil {
		log.Warn("[Epic] could not set needs_split", "item", item.ID, "error", err)
		return
	}
	if !changed {
		return
	}
	reason := fmt.Sprintf("child %s (%q) failed review %d times and needs to be split", item.ID, item.Title, failedRounds)
	if err := s.TriggerReplan(ctx, item.ParentID, reason, []string{item.ID}); err != nil {
		log.Warn("[Epic] re-plan after needs_split failed", "epic", item.ParentID, "child", item.ID, "error", err)
	}
}

// --- Escalation ---

// epicEscalationPending reports whether the epic has an unanswered escalation.
func (s *BacklogService) epicEscalationPending(ctx context.Context, epicID string) bool {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return false
	}
	pending, _, _, err := s.storage.ListPendingGuidanceRequests(ctx, domain.RequestScopeBacklogItem, id.String(), 0)
	if err != nil {
		return false
	}
	for _, p := range pending {
		if strings.HasPrefix(p.QuestionText, epicEscalationPrefix) {
			return true
		}
	}
	return false
}

// escalateEpic asks the epic's owner a question via GuidanceRequest on the epic; open escalations
// pause the epic's child dispatch. At most one escalation per epic is open at a time. It returns
// the guidance request ID ("" on failure).
func (s *BacklogService) escalateEpic(ctx context.Context, epic *backlogdto.BacklogItemData, kind, question string) string {
	mu := s.epicLock(epic.ID)
	mu.Lock()
	defer mu.Unlock()
	return s.escalateEpicLocked(ctx, epic, kind, question)
}

// escalateEpicLocked is escalateEpic for a caller already holding the epic lock; the
// check-then-create must be atomic or two racing callers open two escalations.
func (s *BacklogService) escalateEpicLocked(ctx context.Context, epic *backlogdto.BacklogItemData, kind, question string) string {
	id, err := uuid.Parse(epic.ID)
	if err != nil {
		return ""
	}
	pending, _, _, err := s.storage.ListPendingGuidanceRequests(ctx, domain.RequestScopeBacklogItem, id.String(), 0)
	if err != nil {
		log.Warn("[Epic] list pending guidance failed", "epic", epic.ID, "error", err)
		return ""
	}
	for _, p := range pending {
		if strings.HasPrefix(p.QuestionText, epicEscalationPrefix) {
			return p.ID
		}
	}
	row, err := s.storage.CreateGuidanceRequest(ctx, domain.CreateGuidanceRequestInput{
		Scope:        domain.RequestScopeBacklogItem,
		ItemID:       &id,
		QuestionText: fmt.Sprintf("%s%s: %s", epicEscalationPrefix, kind, question),
		QuestionType: domain.QuestionTypeShortAnswer,
	})
	if err != nil {
		log.Warn("[Epic] escalation failed", "epic", epic.ID, "kind", kind, "error", err)
		return ""
	}
	log.Info("[Epic] escalated to owner", "epic", epic.ID, "kind", kind, "guidance", row.ID)
	return row.ID
}

// escalateEpicDependencyCycle asks the owner how to resolve a rejected edge between two children of
// one epic: the planner tried to wire a cycle, which no amount of retrying fixes.
func (s *BacklogService) escalateEpicDependencyCycle(ctx context.Context, edge backlogdto.BacklogItemDependencyEdge) {
	blocked, err := s.storage.GetBacklogItem(ctx, edge.BlockedID)
	if err != nil || blocked.ParentID == "" {
		return
	}
	blocker, err := s.storage.GetBacklogItem(ctx, edge.BlockerID)
	if err != nil || blocker.ParentID != blocked.ParentID {
		return
	}
	epic, err := s.storage.GetBacklogItem(ctx, blocked.ParentID)
	if err != nil {
		return
	}
	s.escalateEpic(ctx, epic, "dependency cycle", fmt.Sprintf("Making %q depend on %q would introduce a cycle. How should the dependencies be resolved?", blocked.Title, blocker.Title))
}

// OnChildCriteriaAmbiguous handles a child session reporting that it cannot tell what "done"
// means. The first report re-plans the epic with the question (the one clarification); a second
// report for the same child escalates to the owner.
func (s *BacklogService) OnChildCriteriaAmbiguous(ctx context.Context, child *backlogdto.BacklogItemData, detail string) {
	if child == nil || child.ParentID == "" {
		return
	}
	epic, err := s.storage.GetBacklogItem(ctx, child.ParentID)
	if err != nil {
		return
	}
	detail = epicplan.SanitizeText(detail, 300)
	marker := "criteria ambiguity in child " + child.ID
	for _, e := range epicplan.ParseLog(epic.PlanLog) {
		if strings.HasPrefix(e.Reason, marker) {
			s.escalateEpic(ctx, epic, "criteria ambiguity", fmt.Sprintf("Child %q still cannot determine done after a clarification: %q. Please clarify.", child.Title, detail))
			return
		}
	}
	if err := s.TriggerReplan(ctx, epic.ID, fmt.Sprintf("%s: %s", marker, detail), []string{child.ID}); err != nil {
		log.Warn("[Epic] clarification re-plan failed", "epic", epic.ID, "error", err)
	}
}

// --- Budget ---

// epicBudgetExceeded refreshes the epic's token usage and escalates the first time it exceeds the
// budget. An epic with no budget is never exceeded.
func (s *BacklogService) epicBudgetExceeded(ctx context.Context, epic *backlogdto.BacklogItemData) bool {
	if epic.EpicBudgetTokens <= 0 {
		return false
	}
	used := s.epicTokensUsed(ctx, epic.ID)
	if used > 0 && used != epic.TokenBudgetUsed {
		if err := s.storage.Repo.SetEpicTokenUsage(ctx, epic.ID, used); err != nil {
			log.Warn("[Epic] could not persist token usage", "epic", epic.ID, "error", err)
		}
	}
	if !epicplan.BudgetExceeded(used, epic.EpicBudgetTokens) {
		return false
	}
	if s.epicEscalationPending(ctx, epic.ID) {
		return true
	}
	// Answering the escalation must be able to resume the epic: the budget is raised by half for the
	// continuation (an owner who wants to stop archives the epic), so the next sweep does not re-ask.
	raised := epic.EpicBudgetTokens + epic.EpicBudgetTokens/2
	if s.escalateEpic(ctx, epic, "budget exceeded", fmt.Sprintf("The epic has consumed %d tokens (budget: %d, raised to %d for the continuation). Answer to continue, or archive the epic to stop.", used, epic.EpicBudgetTokens, raised)) == "" {
		return true // no question reached the owner: keep the budget so the next sweep retries
	}
	if err := s.storage.Repo.SetEpicBudget(ctx, epic.ID, raised); err != nil {
		log.Warn("[Epic] could not raise the epic budget", "epic", epic.ID, "error", err)
	}
	return true
}

// epicTokensUsed sums the tokens (input, output and cache-creation; cache reads are not billed as
// new work) of every child session. Unknown token data counts as zero.
func (s *BacklogService) epicTokensUsed(ctx context.Context, epicID string) int64 {
	if s.epicTokensFn != nil {
		return s.epicTokensFn(ctx, epicID)
	}
	if s.tokenStore == nil {
		return 0
	}
	children, err := s.storage.Repo.ListEpicChildren(ctx, epicID)
	if err != nil {
		return 0
	}
	convByTmux := map[string]string{}
	for _, rec := range s.storage.ListSessionRecords() {
		if rec.SessionID != "" && rec.ConversationID != "" {
			convByTmux[rec.SessionID] = rec.ConversationID
		}
	}
	var total int64
	for _, c := range children {
		sessions, err := s.storage.ListItemSessions(ctx, c.ID)
		if err != nil {
			continue
		}
		total += sumSessionTokens(s.tokenStore, convByTmux, sessions)
	}
	return total
}

// sumSessionTokens totals the billed tokens of sessions, resolving each tmux session UUID to the
// conversation UUID the token store is keyed by. Sessions with no parsed transcript count as zero.
func sumSessionTokens(store tokens.TokenStoreReader, convByTmux map[string]string, sessions []backlogdto.ItemSessionSummary) int64 {
	var total int64
	for _, is := range sessions {
		if r := store.GetByUUID(convByTmux[is.SessionUUID]); r != nil {
			total += r.TotalInput + r.TotalOutput + r.CacheCreation
		}
	}
	return total
}

// --- Child completion ---

// OnEpicChildDone re-evaluates the epic's siblings the moment a child reaches done instead of
// waiting for the next sweep. An integration child that passed marks the epic ready to close.
func (s *BacklogService) OnEpicChildDone(ctx context.Context, child *backlogdto.BacklogItemData) {
	if child == nil || child.ParentID == "" {
		return
	}
	if child.IsIntegrationChild {
		if err := s.storage.AppendProgressNote(ctx, child.ParentID, -1, "Integration check passed: every child is done and the epic can be closed.", ""); err != nil {
			log.Warn("[Epic] could not note passed integration check", "epic", child.ParentID, "error", err)
		}
		return
	}
	if err := s.DequeueNextQueuedItems(ctx); err != nil {
		log.Warn("[Epic] dequeue after child done failed", "epic", child.ParentID, "child", child.ID, "error", err)
	}
}

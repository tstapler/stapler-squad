package backlogsvc

// Epic decomposition: an epic item is decomposed by a planner (triage-role) session into a DAG of
// child items. This file holds the service rules around it: normalizing epic and child items at
// creation, holding children back at dispatch, validating the finished plan, re-planning, and
// escalating to the owner. The pure rules live in session/epicplan; the lifecycle outside the
// planner (planner runs, promotion, close, recovery sweep) lives in backlogsvc/epicflow.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/epicflow"
	"github.com/tstapler/stapler-squad/session/backlogstore"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/tokens"
)

// epicEscalationPrefix starts every escalation question so a pending one is recognizable: it
// pauses the epic's dispatch and coalesces repeated escalations.
const epicEscalationPrefix = epicplan.EscalationPrefix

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

// NormalizeEpicItem applies the epic rules to an item about to be created: an epic takes no
// pipeline mode (its triage prompt is the planner's, chosen by item type); a child (parent_id, or discovered_from a child) is validated
// against its epic and made auto-dispatchable. Plain items pass through unchanged.
func (s *BacklogService) NormalizeEpicItem(ctx context.Context, data *backlogdto.BacklogItemData) error {
	if data.ItemType != "" && data.ItemType != epicplan.ItemTypeEpic {
		return fmt.Errorf("unknown item_type %q", data.ItemType)
	}
	if data.ItemType == "" && data.ParentID == "" && data.DiscoveredFromItemID == "" && data.ItemSubtype == "" {
		return nil
	}
	if !s.epicItemsEnabled() {
		return epicflow.ErrDisabled
	}
	if err := s.inheritParentFromDiscovery(ctx, data); err != nil {
		return err
	}
	if data.ItemType == epicplan.ItemTypeEpic {
		if data.ParentID != "" {
			return errors.New("an epic cannot be a child of another epic")
		}
		data.PipelineMode = ""
		data.PlanVersion = 1
		data.ItemSubtype = ""
		data.EpicConcurrencyCap = clampEpicCap(data.EpicConcurrencyCap)
		// The owner approves an epic's plan by hand, and an epic is never worked directly.
		data.AutoApprovePlan, data.SkipPlanning, data.AutoSpawnSession = false, false, false
		return nil
	}
	if data.ParentID == "" {
		return errors.New("item_subtype requires parent_id")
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
	source, err := s.discoverySource(ctx, data.DiscoveredFromItemID)
	if err != nil {
		return err
	}
	if data.ParentID == "" {
		data.ParentID = source.ParentID
	}
	if data.ParentID != source.ParentID {
		return fmt.Errorf("discovered_from_item_id %s belongs to a different epic than parent_id %s", data.DiscoveredFromItemID, data.ParentID)
	}
	return nil
}

// discoverySource loads the epic child a new item was discovered from.
func (s *BacklogService) discoverySource(ctx context.Context, id string) (*backlogdto.BacklogItemData, error) {
	source, err := s.storage.GetBacklogItem(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("discovered_from_item_id %s: %w", id, err)
	}
	if source.ParentID == "" {
		return nil, fmt.Errorf("discovered_from_item_id %s is not an epic child", id)
	}
	return source, nil
}

func (s *BacklogService) normalizeEpicChild(ctx context.Context, data *backlogdto.BacklogItemData) error {
	parent, err := s.storage.GetBacklogItem(ctx, data.ParentID)
	if err != nil {
		return fmt.Errorf("parent_id %s: %w", data.ParentID, err)
	}
	if parent.ItemType != epicplan.ItemTypeEpic {
		return fmt.Errorf("parent_id %s: %w", data.ParentID, ErrNotEpic)
	}
	if st := domain.BacklogStatus(parent.Status); st == domain.BacklogStatusDone || st == domain.BacklogStatusArchived {
		return fmt.Errorf("parent_id %s: the epic is %s", data.ParentID, st)
	}
	if err := epicplan.ValidateSubtype(data.ItemSubtype); err != nil {
		return err
	}
	if data.ItemSubtype == epicplan.SubtypeIntegration {
		return errors.New("integration children are created automatically after planning")
	}
	if criteria, err := data.AcceptanceCriteria.Parse(); err != nil || len(criteria) == 0 {
		return errors.New("an epic child needs at least one acceptance criterion")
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
		if !c.IsIntegrationChild && c.Status != string(domain.BacklogStatusArchived) {
			n++
		}
	}
	return n
}

// CreateEpicChild normalizes and stores an epic child under the epic's lock, so concurrent
// creations cannot pass the child limit together. Only the epic's planner reaches it.
func (s *BacklogService) CreateEpicChild(ctx context.Context, data backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error) {
	if data.ParentID == "" {
		return nil, errors.New("parent_id is required")
	}
	mu := s.epicLock(data.ParentID)
	mu.Lock()
	defer mu.Unlock()
	if err := s.NormalizeEpicItem(ctx, &data); err != nil {
		return nil, err
	}
	data.Status = string(domain.BacklogStatusIdea) // only a validated plan promotes a child
	return s.storage.CreateBacklogItem(ctx, data)
}

// ProposeDiscoveredWork records work an epic child's session found outside its scope. The item
// is stored outside the epic (the planner alone adds children) and the epic is re-planned.
func (s *BacklogService) ProposeDiscoveredWork(ctx context.Context, data backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error) {
	if !s.epicItemsEnabled() {
		return nil, epicflow.ErrDisabled
	}
	source, err := s.discoverySource(ctx, data.DiscoveredFromItemID)
	if err != nil {
		return nil, err
	}
	data.ItemType, data.ItemSubtype, data.ParentID, data.FileBoundaries = "", "", "", nil
	data.RepoPath = source.RepoPath
	data.Status = string(domain.BacklogStatusIdea)
	created, err := s.storage.CreateBacklogItem(ctx, data)
	if err != nil {
		return nil, err
	}
	reason := fmt.Sprintf("child %s discovered new work, recorded as item %s outside the epic: %q", source.ID, created.ID, created.Title)
	if err := s.TriggerReplan(ctx, source.ParentID, reason, []string{created.ID}); err != nil {
		log.Warn("[Epic] re-plan after discovered_from failed", "epic", source.ParentID, "item", created.ID, "error", err)
	}
	return created, nil
}

// --- Dispatch holds ---

// epicHold is why an epic child must wait.
type epicHold struct {
	reason  domain.StuckReason
	message string
}

func escalationHold(message string) *epicHold {
	return &epicHold{domain.StuckReasonBlockedByEpicEscalation, message}
}

// epicSweepEntry is what one dequeue sweep learned about an epic: the epic itself (nil when the
// item's parent is not an epic) and the epic-wide hold, so the epic-wide lookups run once per
// epic rather than once per candidate child.
type epicSweepEntry struct {
	epic *backlogdto.BacklogItemData
	hold *epicHold
}

// epicSweepCache memoizes epic lookups within one dequeue sweep.
type epicSweepCache map[string]*epicSweepEntry

// epicDispatchHold decides whether an epic child must wait. It returns nil when the item is not
// an epic child or may run. Anything it cannot verify holds the child.
func (s *BacklogService) epicDispatchHold(ctx context.Context, item *backlogdto.BacklogItemData, cache epicSweepCache) *epicHold {
	if item.ParentID == "" {
		return nil
	}
	entry, ok := cache[item.ParentID]
	if !ok {
		entry = &epicSweepEntry{}
		cache[item.ParentID] = entry
		switch loaded, err := s.storage.GetBacklogItem(ctx, item.ParentID); {
		case err != nil:
			log.Warn("[Epic] cannot load epic; holding child", "item", item.ID, "epic", item.ParentID, "error", err)
			entry.hold = escalationHold("could not load the epic")
		case loaded.ItemType == epicplan.ItemTypeEpic:
			entry.epic = loaded
			entry.hold = s.epicWideHold(ctx, loaded)
		}
	}
	if entry.hold != nil {
		return entry.hold
	}
	if entry.epic == nil {
		return nil
	}
	return s.epicLimitHold(ctx, item, entry.epic)
}

// epicWideHold is the hold that applies to every child of the epic.
func (s *BacklogService) epicWideHold(ctx context.Context, epic *backlogdto.BacklogItemData) *epicHold {
	switch {
	case !s.epicItemsEnabled():
		return escalationHold("epic items are turned off (feature flag epic_items_enabled)")
	case epic.Status != string(domain.BacklogStatusReady):
		return escalationHold(fmt.Sprintf("the epic is %s; children run only while it is ready", epic.Status))
	case epic.PlanValidatedVersion != epic.PlanVersion:
		return escalationHold("the epic plan has not passed validation")
	case !epic.PlanApproved:
		return escalationHold("waiting for the owner to approve the epic plan")
	}
	if pending, err := s.pendingEscalation(ctx, epic.ID); err != nil || pending {
		return escalationHold("the epic has an open escalation; answer it to resume dispatch")
	}
	if answers, err := s.epicFlow.UnconsumedAnswers(ctx, epic); err != nil || len(answers) > 0 {
		return escalationHold("the owner's answer has not reached the planner yet")
	}
	if s.epicBudgetExceeded(ctx, epic) {
		return escalationHold("the epic exceeded its token budget")
	}
	return nil
}

// epicLimitHold applies the concurrency cap and file overlap. An item already under way
// (in_progress, review, pr_pending) being reopened is measured against running siblings only, so
// two idle ones cannot hold each other forever.
func (s *BacklogService) epicLimitHold(ctx context.Context, item, epic *backlogdto.BacklogItemData) *epicHold {
	siblings, err := s.storage.Repo.ListEpicActiveSiblings(ctx, epic.ID, item.ID)
	if err != nil {
		log.Warn("[Epic] cannot list active siblings; holding child", "epic", epic.ID, "error", err)
		return &epicHold{domain.StuckReasonBlockedByEpicCap, "could not verify the epic's concurrency cap"}
	}
	reopen := slices.Contains([]domain.BacklogStatus{domain.BacklogStatusInProgress, domain.BacklogStatusReview, domain.BacklogStatusPRPending}, domain.BacklogStatus(item.Status))
	running := 0
	var contenders []backlogdto.BacklogItemData
	for _, sib := range siblings {
		st := domain.BacklogStatus(sib.Status)
		if reopen && st != domain.BacklogStatusInProgress {
			continue
		}
		if st != domain.BacklogStatusPRPending {
			running++
		}
		contenders = append(contenders, sib)
	}
	if limit := epicplan.CapOrDefault(epic.EpicConcurrencyCap); running >= limit {
		return &epicHold{domain.StuckReasonBlockedByEpicCap, fmt.Sprintf("the epic already has %d/%d children under way", running, limit)}
	}
	for _, sib := range contenders {
		if hits := epicplan.OverlappingBoundaries(item.FileBoundaries, sib.FileBoundaries); len(hits) > 0 {
			return &epicHold{domain.StuckReasonBlockedByFileOverlap, fmt.Sprintf("file boundaries overlap in-flight sibling %q: %s", sib.Title, quotedList(hits))}
		}
	}
	return nil
}

// holdIfEpicChildMustWait records and returns why a single item may not start or reopen now.
func (s *BacklogService) holdIfEpicChildMustWait(ctx context.Context, item *backlogdto.BacklogItemData) *epicHold {
	hold := s.epicDispatchHold(ctx, item, epicSweepCache{})
	if hold != nil {
		s.holdEpicChild(ctx, item, hold)
	}
	return hold
}

// LockEpicChildStart takes the epic's spawn lock and applies the child's holds. On success the
// caller writes the in_progress status and then calls unlock. Any other item passes unlocked.
func (s *BacklogService) LockEpicChildStart(ctx context.Context, item *backlogdto.BacklogItemData) (unlock func(), err error) {
	unlock = s.lockEpicSpawn(item.ParentID)
	if hold := s.holdIfEpicChildMustWait(ctx, item); hold != nil {
		unlock()
		return nil, fmt.Errorf("epic child cannot start: %s", hold.message)
	}
	return unlock, nil
}

// DispatchHeld reports that an epic child may not be started or reopened now, so a remediation
// gate spends no attempt on it. A lifted hold's stuck rows are resolved here.
func (s *BacklogService) DispatchHeld(ctx context.Context, itemID string) bool {
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return false
	}
	if s.holdIfEpicChildMustWait(ctx, item) != nil {
		return true
	}
	if item.ParentID != "" {
		s.clearEpicHolds(ctx, item.ID)
	}
	return false
}

// ReviewReopenHeld is DispatchHeld for the review-reopen gate. A failed integration check is
// handed off rather than reworked, so it is never held there while epics are on.
func (s *BacklogService) ReviewReopenHeld(ctx context.Context, itemID string) bool {
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	if err == nil && item.IsIntegrationChild && s.epicItemsEnabled() {
		return false
	}
	return s.DispatchHeld(ctx, itemID)
}

// lockEpicSpawn serializes check-then-spawn across one epic's children; plain items need none.
func (s *BacklogService) lockEpicSpawn(parentID string) (unlock func()) {
	if parentID == "" {
		return func() {}
	}
	mu, _ := s.epicSpawnLocks.LoadOrStore(parentID, new(sync.Mutex))
	lock := mu.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

// tryLockEpicSpawn is lockEpicSpawn that gives up instead of waiting.
func (s *BacklogService) tryLockEpicSpawn(parentID string) (unlock func(), ok bool) {
	if parentID == "" {
		return func() {}, true
	}
	mu, _ := s.epicSpawnLocks.LoadOrStore(parentID, new(sync.Mutex))
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return nil, false
	}
	return lock.Unlock, true
}

// holdEpicChild records the hold as a durable stuck row so the item detail view explains it.
func (s *BacklogService) holdEpicChild(ctx context.Context, item *backlogdto.BacklogItemData, hold *epicHold) {
	for _, other := range epicHoldReasons {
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

var epicHoldReasons = []domain.StuckReason{
	domain.StuckReasonBlockedByEpicCap, domain.StuckReasonBlockedByFileOverlap, domain.StuckReasonBlockedByEpicEscalation,
}

// clearEpicHolds resolves every epic hold row on an item that is no longer held.
func (s *BacklogService) clearEpicHolds(ctx context.Context, itemID string) {
	for _, reason := range epicHoldReasons {
		if _, err := s.storage.ResolveStuck(ctx, itemID, reason); err != nil {
			log.Warn("[Epic] ResolveStuck failed", "item", itemID, "reason", reason, "error", err)
		}
	}
}

// --- Plan completion ---

// CompleteEpicPlanning checks the decomposition (contract and tracer-bullet first, no cycles) and
// creates the integration child. It does not mark the plan validated: only a successful planner
// run or the owner does (finalizeEpicPlan). A violation the planner can fix returns
// ErrEpicPlanInvalid; a dependency cycle also escalates to the owner.
func (s *BacklogService) CompleteEpicPlanning(ctx context.Context, epicID string) (*EpicPlanOutcome, error) {
	epic, err := s.storage.GetBacklogItem(ctx, epicID)
	if err != nil {
		return nil, fmt.Errorf("load epic: %w", err)
	}
	if epic.ItemType != epicplan.ItemTypeEpic {
		return nil, ErrNotEpic
	}
	children, err := s.storage.Repo.ListEpicPlanChildren(ctx, epic.ID)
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

// planChildren converts the epic's plan children into planner-visible nodes.
func (s *BacklogService) planChildren(ctx context.Context, children []backlogdto.BacklogItemData) ([]epicplan.Child, []string, error) {
	var out []epicplan.Child
	var ids []string
	for _, c := range children {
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

// ensureEpicIntegrationChild creates the integration child once and makes it wait on children
// added since. A check that already started without them is replaced.
func (s *BacklogService) ensureEpicIntegrationChild(ctx context.Context, epic *backlogdto.BacklogItemData, siblingIDs []string) (*backlogdto.BacklogItemData, error) {
	if err := s.epicFlow.SupersedeStaleIntegration(ctx, epic); err != nil {
		return nil, err
	}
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
	return s.replan(ctx, replanRequest{epicID: epicID, reason: reason, changed: changedChildren})
}

// replanForOwner re-plans on the owner's own answer, which may go past the automatic limit.
func (s *BacklogService) replanForOwner(ctx context.Context, epicID, reason string) error {
	return s.replan(ctx, replanRequest{epicID: epicID, reason: reason, byOwner: true})
}

type replanRequest struct {
	epicID  string
	reason  string
	changed []string
	byOwner bool
}

func (s *BacklogService) replan(ctx context.Context, req replanRequest) error {
	epic, err := s.recordEpicReplan(ctx, req)
	if err != nil || epic == nil {
		return err
	}
	// Outside the epic lock: respawning a planner is slow, and RecordReplan's compare-and-swap
	// already made this re-plan the single winner of its version.
	return s.respawnEpicPlanner(ctx, epic.ID)
}

// recordEpicReplan books a re-plan under the epic lock. It returns the epic to respawn a planner
// for, or nil when nothing needs respawning (flag off, finished epic, limit escalation, lost race).
func (s *BacklogService) recordEpicReplan(ctx context.Context, req replanRequest) (*backlogdto.BacklogItemData, error) {
	if !s.epicItemsEnabled() {
		return nil, nil //nolint:nilnil // nil epic means nothing to respawn: the feature is off
	}
	mu := s.epicLock(req.epicID)
	mu.Lock()
	defer mu.Unlock()

	epic, err := s.storage.GetBacklogItem(ctx, req.epicID)
	if err != nil {
		return nil, fmt.Errorf("load epic: %w", err)
	}
	if epic.ItemType != epicplan.ItemTypeEpic {
		return nil, ErrNotEpic
	}
	if st := domain.BacklogStatus(epic.Status); st == domain.BacklogStatusDone || st == domain.BacklogStatusArchived {
		s.evictEpicLock(req.epicID)
		return nil, nil //nolint:nilnil // nil epic means nothing to respawn: a finished epic is not re-planned
	}
	if epic.PlanVersion >= epicplan.MaxPlanVersion && !req.byOwner {
		s.escalateEpicLocked(ctx, epic, "re-plan limit", fmt.Sprintf("The plan has been revised %d times (latest trigger: %s). Answer to allow one more revision, or archive the epic.", epic.PlanVersion, req.reason))
		return nil, nil //nolint:nilnil // nil epic means nothing to respawn: the owner decides after the escalation
	}
	logJSON, err := epicplan.AppendLog(epic.PlanLog, epicplan.LogEntry{
		Version: epic.PlanVersion + 1, Reason: req.reason, ChangedChildren: req.changed, Timestamp: time.Now().UTC(),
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
// to idea and refuses while a planner is already running, which is fine: that planner's finish
// notices the newer plan_version.
func (s *BacklogService) respawnEpicPlanner(ctx context.Context, epicID string) error {
	if !s.HeadlessAvailable() {
		return nil
	}
	_, err := s.TriggerTriage(ctx, connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: epicID}))
	if err != nil && connect.CodeOf(err) != connect.CodeAlreadyExists {
		return fmt.Errorf("respawn epic planner: %w", err)
	}
	return nil
}

// --- Needs split ---

// maybeFlagNeedsSplit marks an epic child that has failed review epicplan.DefaultSplitThreshold
// times and re-plans its epic around it. failedRounds is the number of failed review rounds so far.
func (s *BacklogService) maybeFlagNeedsSplit(ctx context.Context, item *backlogdto.BacklogItemData, failedRounds int) {
	if item.ParentID == "" || item.IsIntegrationChild || !s.epicItemsEnabled() || !epicplan.ShouldSplit(failedRounds, 0) {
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

// pendingEscalation reports whether the epic has an unanswered escalation. Callers hold the
// epic's children back on an error.
func (s *BacklogService) pendingEscalation(ctx context.Context, epicID string) (bool, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return false, fmt.Errorf("parse epic id: %w", err)
	}
	pending, _, _, err := s.storage.ListPendingGuidanceRequests(ctx, domain.RequestScopeBacklogItem, id.String(), 0)
	if err != nil {
		return false, fmt.Errorf("list pending escalations: %w", err)
	}
	return slices.ContainsFunc(pending, func(p *domain.GuidanceRequestData) bool {
		return strings.HasPrefix(p.LegacyQuestionText(), epicEscalationPrefix)
	}), nil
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
		if strings.HasPrefix(p.LegacyQuestionText(), epicEscalationPrefix) {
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
	if err != nil || !s.epicItemsEnabled() {
		return
	}
	s.escalateEpic(ctx, epic, "dependency cycle", fmt.Sprintf("Making %q depend on %q would introduce a cycle. How should the dependencies be resolved?", blocked.Title, blocker.Title))
}

// OnChildCriteriaAmbiguous handles a child session reporting that it cannot tell what "done"
// means. The first question re-plans the epic with it (the one clarification); a second,
// different question from the same child escalates to the owner. A repeat of a question already
// routed (the guidance store returns the same request) does nothing.
func (s *BacklogService) OnChildCriteriaAmbiguous(ctx context.Context, child *backlogdto.BacklogItemData, questionID, detail string) {
	if child == nil || child.ParentID == "" || !s.epicItemsEnabled() {
		return
	}
	epic, err := s.storage.GetBacklogItem(ctx, child.ParentID)
	if err != nil || epic.ItemType != epicplan.ItemTypeEpic {
		return
	}
	detail = epicplan.SanitizeText(detail, 300)
	marker := "criteria ambiguity in child " + child.ID
	asked := "[q:" + questionID + "]"
	entries := epicplan.ParseLog(epic.PlanLog)
	if slices.ContainsFunc(entries, func(e epicplan.LogEntry) bool { return strings.Contains(e.Reason, asked) }) {
		return
	}
	if slices.ContainsFunc(entries, func(e epicplan.LogEntry) bool { return strings.HasPrefix(e.Reason, marker) }) {
		s.escalateEpic(ctx, epic, "criteria ambiguity", fmt.Sprintf("Child %q still cannot determine done after a clarification: %q. Please clarify.", child.Title, detail))
		return
	}
	if err := s.TriggerReplan(ctx, epic.ID, fmt.Sprintf("%s %s: %s", marker, asked, detail), []string{child.ID}); err != nil {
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
	if pending, err := s.pendingEscalation(ctx, epic.ID); err != nil || pending {
		return true
	}
	// Answering the escalation must be able to resume the epic: the budget is raised by half for the
	// continuation (an owner who wants to stop archives the epic), so the next sweep does not re-ask.
	raised := epic.EpicBudgetTokens + epic.EpicBudgetTokens/2
	if s.escalateEpic(ctx, epic, epicplan.BudgetEscalationKind, fmt.Sprintf("The epic has consumed %d tokens (budget: %d, raised to %d for the continuation). Answer to continue, or archive the epic to stop.", used, epic.EpicBudgetTokens, raised)) == "" {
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

// OnEpicChildDone reacts the moment a child reaches done instead of waiting for the next sweep:
// a finished fix re-runs the integration check, a passed check closes the epic, and siblings
// that became unblocked are dispatched.
func (s *BacklogService) OnEpicChildDone(ctx context.Context, child *backlogdto.BacklogItemData) {
	if child == nil || child.ParentID == "" || !s.epicItemsEnabled() {
		return
	}
	epic, err := s.storage.GetBacklogItem(ctx, child.ParentID)
	if err != nil || epic.ItemType != epicplan.ItemTypeEpic {
		return
	}
	if child.IsIntegrationChild {
		if err := s.storage.AppendProgressNote(ctx, epic.ID, -1, "Integration check passed.", ""); err != nil {
			log.Warn("[Epic] could not note passed integration check", "epic", epic.ID, "error", err)
		}
	}
	if slices.Contains(child.Labels, epicplan.IntegrationFixLabel) {
		s.epicFlow.RerunIntegrationAfterFix(ctx, epic)
	}
	s.epicFlow.Close(ctx, epic.ID)
	if err := s.DequeueNextQueuedItems(ctx); err != nil {
		log.Warn("[Epic] dequeue after child done failed", "epic", epic.ID, "child", child.ID, "error", err)
	}
}

package julesrpc

// jules_dispatch_service.go — Epic 2.2: the one guarded, idempotent path from
// "user clicks Dispatch to Jules" to "a billed Jules session exists and a
// local ItemSession records it". See
// project_plans/google-jules-integration/implementation/plan.md's Epic 2.2
// for the full story/task breakdown this file implements.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	connect "connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/config"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/jules"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// ErrJulesDispatchInFlight indicates this item already has an open (or
// racing) Jules dispatch — either a persisted jules_work ItemSession with no
// end time (Task 2.2.1b step 2) or a concurrent call already holding the
// item's in-process mutex (Task 2.2.1a). Both mean the same thing to the
// user ("a dispatch is already in flight for this item"); which guard caught
// it is distinguishable in code, not by a second sentinel.
var ErrJulesDispatchInFlight = errors.New("jules: dispatch already in flight for this item")

// ErrJulesEgressNotAcknowledged indicates checkEgressConsent rejected a
// dispatch because the item's repo isn't in cfg.Jules.EgressAcknowledgedRepos
// yet. classifyJulesDispatchError (backlog_service_jules.go) matches this via
// errors.Is rather than substring-matching the wrapped message, so the
// message text below is free to change without silently reclassifying the
// error as CodeInternal.
var ErrJulesEgressNotAcknowledged = errors.New("egress consent not acknowledged for this repository")

// errJulesConcurrencyCapReached / errJulesDailyCapReached let DispatchToJules
// classify a checkSpendGuards failure into the right "jules dispatch
// rejected" reason (concurrency_cap vs daily_cap) without checkSpendGuards
// itself needing an itemID parameter to log with (Task 2.2.2b).
var (
	errJulesConcurrencyCapReached = errors.New("jules: concurrency cap reached")
	errJulesDailyCapReached       = errors.New("jules: daily cap reached")
)

// julesSessionCreator is the narrow, locally-declared dependency
// JulesDispatchService uses instead of holding a concrete *jules.Client —
// satisfied structurally by it (Dependency Inversion: the consumer owns the
// interface it depends on). A test fake implements this directly, which is
// what lets Task 2.2.1c inject one without a real HTTP round trip.
type JulesSessionCreator interface {
	CreateSession(ctx context.Context, req jules.CreateSessionRequest) (*jules.JulesSession, error)
}

// julesTransitionGuard is the narrow, locally-declared dependency
// JulesDispatchService uses for the guarded status transition and blocker
// check, instead of holding a concrete *BacklogService or duplicating its
// storage/engine fields. *BacklogService (backlog_service_triage.go:720,738)
// satisfies this structurally — both methods live in this same package, so
// the unexported names resolve. Mirrors AutonomousStuckRespawner
// (autonomous_orchestration_service.go:30), this codebase's existing
// convention for one server/services type reaching BacklogService behavior
// via a consumer-owned interface rather than a concrete sibling pointer.
type julesTransitionGuard interface {
	TransitionWithGuard(ctx context.Context, item *backlogdto.BacklogItemData, to domain.BacklogStatus, precondition *backlogdto.BacklogItemPrecondition, triggeredBy string, hasUnresolvedBlockers bool) (*backlogdto.BacklogItemData, error)
	HasUnresolvedBlockers(ctx context.Context, itemID string) (bool, error)
	// CheckStartable reports, without writing, why item cannot be in_progress.
	CheckStartable(ctx context.Context, item *backlogdto.BacklogItemData) error
	// ReserveStart keeps local spawns (of the item, and of its epic siblings)
	// out until release is called.
	ReserveStart(item *backlogdto.BacklogItemData) (release func(), err error)
}

// julesUsageRecorder is the narrow slice of *JulesUsageCounter
// JulesDispatchService needs (Task 4.1.1a). Declared locally — same
// consumer-owned-interface convention as julesSessionCreator above — so a
// test needs no real JulesUsageCounter, and every existing test call site
// that never calls SetUsageCounter keeps working with nil, no-op increments.
type julesUsageRecorder interface {
	IncSessionDispatched()
	IncAPIRateLimited()
	IncAPIError()
}

// ErrJulesItemNotStartable rejects an item that could not move to in_progress
// after the billed session was created.
var ErrJulesItemNotStartable = errors.New("jules: this item cannot be dispatched yet")

// ErrJulesBranchWriteDenied carries the message shown verbatim in the UI.
var ErrJulesBranchWriteDenied = errors.New("Jules branch creation requires write access to the repository. Check your GitHub token's permissions.") //nolint:staticcheck // user-facing sentence

// branchCreateTimeout bounds the GitHub branch calls.
const branchCreateTimeout = 20 * time.Second

// recordTimeout bounds CreateSession and the writes that record its result.
const recordTimeout = time.Minute

// JulesBranchCreator creates a branch from the repository's default branch.
// created is false when the branch already exists.
type JulesBranchCreator func(ctx context.Context, ref githubpkg.RepoRef, branch string) (created bool, err error)

// JulesDispatchResult is what a successful dispatch made.
type JulesDispatchResult struct {
	SessionName jules.JulesSessionName
	// CreatedBranch is empty unless this dispatch created the branch.
	CreatedBranch jules.GitHubBranchRef
}

// JulesDispatchRequest is the dispatch input: ItemID, Branch, Prompt.
// Validated once at construction (NewJulesDispatchRequest) — parse, don't
// validate. Deliberately carries no EgressAcknowledged field (pre-mortem
// P1 #3): consent is a durable, server-side fact
// (config.JulesConfig.EgressAcknowledgedRepos) that only ConfirmEgressConsent
// can write, never a caller-supplied boolean DispatchToJules could trust.
type JulesDispatchRequest struct {
	ItemID string
	Branch jules.GitHubBranchRef
	Prompt string
	// CreateBranchIfMissing creates Branch on GitHub before dispatching.
	CreateBranchIfMissing bool
}

// NewJulesDispatchRequest validates branch and prompt at construction time
// (parse, don't validate) — a JulesDispatchRequest that exists is already
// known-valid. No egressAck parameter; see the type's doc comment.
func NewJulesDispatchRequest(itemID, branch, prompt string) (JulesDispatchRequest, error) {
	if itemID == "" {
		return JulesDispatchRequest{}, fmt.Errorf("jules: item id must not be empty")
	}
	branchRef, err := jules.ParseGitHubBranchRef(branch)
	if err != nil {
		return JulesDispatchRequest{}, err
	}
	if prompt == "" {
		return JulesDispatchRequest{}, fmt.Errorf("jules: prompt must not be empty")
	}
	return JulesDispatchRequest{ItemID: itemID, Branch: branchRef, Prompt: prompt}, nil
}

// JulesDispatcher is the consumer-defined interface RPC handlers (Epic 2.4)
// depend on. Deliberately not a widening of SessionCreator (ADR-001): a
// Jules dispatch has no tmux ProcessManager and no *session.Instance.
type JulesDispatcher interface {
	DispatchToJules(ctx context.Context, item *backlogdto.BacklogItemData, req JulesDispatchRequest) (JulesDispatchResult, error)
}

// JulesDispatchService is the JulesDispatcher implementation: guards
// (in-flight mutex -> persisted-open-session check -> egress -> spend caps
// -> blocker check) -> reserve ItemSession -> CreateSession -> confirm ->
// transitionWithGuard to in_progress.
//
// usage (julesUsageRecorder, Task 4.1.1a) is nil until SetUsageCounter is
// called — server/dependencies.go wires the process-wide *JulesUsageCounter
// after construction, mirroring SetPoller elsewhere in this package. Every
// Inc call below is nil-safe, so no existing test that never calls
// SetUsageCounter needs updating.
type JulesDispatchService struct {
	storage         *session.Storage
	transitionGuard julesTransitionGuard
	client          JulesSessionCreator
	sources         *jules.JulesSourceRegistry
	// cfgFn is called fresh on every read (checkEgressConsent,
	// checkSpendGuards) instead of holding a *config.Config captured once at
	// construction time. config.LoadConfig() re-reads config.json from disk
	// and returns a brand-new *Config allocation on every call, so a frozen
	// pointer here would never observe a write made by
	// JulesConfigService.ConfirmEgressConsent/UpdateJulesConfig/
	// RevokeEgressConsent (which each call config.LoadConfig() fresh, mutate,
	// and save) without a server restart. Mirrors the QuotaConfig accessor in
	// server/dependencies.go (BuildRuntimeDeps' quotaGate construction).
	cfgFn        func() *config.Config
	usage        julesUsageRecorder
	createBranch JulesBranchCreator

	// itemLocks holds one *sync.Mutex per item ID, lazily created on first
	// use — the in-process double-click guard (Task 2.2.1a). A per-item
	// TryLock, not singleflight.Group: singleflight hands the *first*
	// caller's result to every waiter, which would give a racing second
	// caller a fabricated success instead of ErrJulesDispatchInFlight.
	itemLocks sync.Map
}

// NewJulesDispatchService constructs a JulesDispatchService. transitionGuard
// is passed as the already-constructed *BacklogService at the call site
// (Task 2.4.4a) — no late-binding setter is needed, unlike
// AutonomousStuckRespawner. cfgFn is called fresh on every guard check — pass
// config.LoadConfig itself (or an equivalent closure), never a
// pre-loaded *config.Config value, or config edits (egress consent, spend
// caps) will never be observed without a server restart. See the cfgFn field
// doc comment.
func NewJulesDispatchService(storage *session.Storage, transitionGuard julesTransitionGuard, client JulesSessionCreator, sources *jules.JulesSourceRegistry, cfgFn func() *config.Config) *JulesDispatchService {
	return &JulesDispatchService{
		storage:         storage,
		transitionGuard: transitionGuard,
		client:          client,
		sources:         sources,
		cfgFn:           cfgFn,
		createBranch:    githubpkg.CreateBranchFromDefault,
	}
}

// SetBranchCreator replaces the GitHub branch creator, for tests.
func (s *JulesDispatchService) SetBranchCreator(c JulesBranchCreator) {
	s.createBranch = c
}

// itemMutex returns (creating if necessary) the per-item mutex backing the
// double-click guard.
func (s *JulesDispatchService) itemMutex(itemID string) *sync.Mutex {
	lockVal, _ := s.itemLocks.LoadOrStore(itemID, &sync.Mutex{})
	return lockVal.(*sync.Mutex)
}

// SetUsageCounter wires the process-wide *JulesUsageCounter dependency
// post-construction (Task 4.1.1a) — needed because server/dependencies.go
// constructs the counter alongside, not before, this service. nil (the
// zero value) is safe: every increment call site below is nil-guarded.
func (s *JulesDispatchService) SetUsageCounter(usage julesUsageRecorder) {
	s.usage = usage
}

// julesSpendGuardMu serializes the check-count-then-reserve window (Task
// 2.2.1b steps 2-6's reservation write) across ALL items, not just the same
// one. itemMutex (the per-item TryLock above) only serializes concurrent
// dispatches to the *same* item; without this global lock, two *different*
// items dispatched concurrently near MaxConcurrentJulesSessions/
// MaxJulesSessionsPerDay can each independently observe a stale under-limit
// open-session count and both proceed to CreateSession, overshooting the
// hard ceiling ADR-004 promises to enforce
// (project_plans/google-jules-integration/decisions/ADR-004-defensive-spend-controls.md).
// Jules dispatch is not a hot path, so a single package-level lock here is
// cheap. It is released right after the reservation row is durably written
// (DispatchToJules) — before the billed client.CreateSession call, and also
// around GitHub branch creation — so a
// slow Jules API response never blocks other items' dispatch checks.
var julesSpendGuardMu sync.Mutex

// logDispatchRejected emits the Observability Plan's "jules dispatch
// rejected" line. reason is one of: not_configured, no_egress_ack,
// source_not_registered, in_flight, concurrency_cap, daily_cap, no_branch
// (emitted by NewJulesDispatchRequest's caller, not this service),
// unresolved_blockers. Logged at Info, not Error — these are expected
// user-facing outcomes, not failures.
func (s *JulesDispatchService) logDispatchRejected(itemID, reason string) {
	log.Info("jules dispatch rejected", "item_id", itemID, "reason", reason)
}

// DispatchToJules implements the reserve -> create -> confirm sequence
// (Task 2.2.1b). Each guard returns immediately on failure; nothing is written
// to GitHub and client.CreateSession (the only billed call) is not reached
// unless every guard before it passed.
func (s *JulesDispatchService) DispatchToJules(ctx context.Context, item *backlogdto.BacklogItemData, req JulesDispatchRequest) (JulesDispatchResult, error) {
	var none JulesDispatchResult
	// 1. In-process mutex guard (double-click). Released via defer once the
	// whole sequence below finishes — see the type's itemLocks doc comment.
	mu := s.itemMutex(item.ID)
	if !mu.TryLock() {
		s.logDispatchRejected(item.ID, "in_flight")
		return none, fmt.Errorf("jules: dispatch already in flight for item %s: %w", item.ID, ErrJulesDispatchInFlight)
	}
	defer mu.Unlock()

	// Taken before julesSpendGuardMu: it can block on the epic's spawn lock,
	// which a dispatch holds while it re-takes julesSpendGuardMu.
	release, err := s.transitionGuard.ReserveStart(item)
	if err != nil {
		s.logDispatchRejected(item.ID, "start_in_flight")
		return none, fmt.Errorf("%w: %w", ErrJulesDispatchInFlight, err)
	}
	defer release()
	// Read again: the caller's copy predates any spawn ReserveStart waited for.
	item, err = s.storage.GetBacklogItem(ctx, item.ID)
	if err != nil {
		return none, fmt.Errorf("jules: re-reading item: %w", err)
	}

	// 1b. Global spend-guard lock (Bug fix, cross-item TOCTOU race): held from
	// here through the reservation write in step 6 below, so no other item's
	// dispatch can read a stale open-session count while this one is
	// mid-check. Released explicitly, not deferred for the whole function, so
	// it never spans the billed client.CreateSession call. See the
	// julesSpendGuardMu doc comment.
	julesSpendGuardMu.Lock()
	spendGuardUnlocked := false
	unlockSpendGuard := func() {
		if !spendGuardUnlocked {
			julesSpendGuardMu.Unlock()
			spendGuardUnlocked = true
		}
	}
	defer unlockSpendGuard()

	// 2. Persisted-state duplicate check (Gap 3) — the guard that actually
	// enforces "at most one open Jules session per item" against durable
	// state, since the mutex above is released the instant each call
	// returns. Fetched once here and reused by checkSpendGuards' concurrency
	// count below, rather than querying ListOpenJulesItemSessions twice.
	openSessions, err := s.storage.ListOpenJulesItemSessions(ctx)
	if err != nil {
		return none, fmt.Errorf("jules: listing open sessions: %w", err)
	}
	for _, open := range openSessions {
		if open.ItemID == item.ID {
			s.logDispatchRejected(item.ID, "in_flight")
			return none, fmt.Errorf("jules: item %s already has an open dispatch: %w", item.ID, ErrJulesDispatchInFlight)
		}
	}

	// 3. Egress consent — read-only membership check, never a write path.
	if err := s.checkEgressConsent(item); err != nil {
		reason := "no_egress_ack"
		if errors.Is(err, jules.ErrJulesNotConfigured) {
			reason = "not_configured"
		}
		s.logDispatchRejected(item.ID, reason)
		return none, err
	}

	// 4. Spend guards — concurrency ceiling + daily cap, enforced before any
	// billed call (Risk Control's blast-radius guard, ADR-004).
	if err := s.checkSpendGuards(ctx, openSessions); err != nil {
		s.logDispatchRejected(item.ID, spendRejectionReason(err))
		return none, err
	}

	// 5. Blocker gate (Gap 2), before any reservation or billed call.
	if err := s.checkBlockers(ctx, item.ID); err != nil {
		s.logDispatchRejected(item.ID, "unresolved_blockers")
		return none, err
	}

	// 6. Resolve owner/repo -> JulesSourceName, reserve, create, confirm.
	ref, err := resolveJulesOwnerRepo(item.RepoPath)
	if err != nil {
		return none, fmt.Errorf("jules: %w", err)
	}
	sourceName, err := s.sources.Resolve(ctx, ref.Owner(), ref.Repo())
	if err != nil {
		s.logDispatchRejected(item.ID, "source_not_registered")
		return none, err
	}

	// Checked before any GitHub write or billed call: the transition below is
	// the last step, so failing there would leave a running session behind.
	if err := s.transitionGuard.CheckStartable(ctx, item); err != nil {
		s.logDispatchRejected(item.ID, "not_startable")
		return none, fmt.Errorf("%w: %w", ErrJulesItemNotStartable, err)
	}

	var createdBranch jules.GitHubBranchRef
	if req.CreateBranchIfMissing {
		// GitHub can be slow, so other items' dispatches must not wait on it.
		// The per-item mutex is still held; the caps are read again afterwards.
		unlockSpendGuard()
		createdBranch, err = s.ensureBranch(ctx, ref, req.Branch)
		if err != nil {
			s.logDispatchRejected(item.ID, "branch_create_failed")
			return none, err
		}
		julesSpendGuardMu.Lock()
		spendGuardUnlocked = false
		// The item and consent may have changed during the GitHub calls.
		item, err = s.recheckAfterBranch(ctx, item)
		if err != nil {
			s.logDispatchRejected(req.ItemID, "changed_during_branch_create")
			if createdBranch != "" {
				err = fmt.Errorf("branch %s was created; retrying reuses it: %w", createdBranch, err)
			}
			return none, err
		}
	}

	log.Info("jules dispatch requested", "item_id", item.ID, "repo", ref.String(), "branch", string(req.Branch), "source_name", string(sourceName))

	reservationUUID := domain.JulesPendingUUIDPrefix + uuid.New().String()
	reservation, err := s.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: reservationUUID,
		SessionRole: instance.SessionRoleJulesWork,
	})
	if err != nil {
		return none, fmt.Errorf("jules: creating item session reservation: %w", err)
	}

	// The reservation row above is now durably visible to the next
	// ListOpenJulesItemSessions call, so it's safe to let another item's
	// dispatch proceed past the global lock now — the billed call below can
	// be slow and must not serialize unrelated items' dispatch checks.
	unlockSpendGuard()

	// From here a billed session may exist, so a caller hanging up must not
	// stop it being recorded.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()

	julesSession, createErr := s.client.CreateSession(ctx, jules.CreateSessionRequest{
		Prompt:         req.Prompt,
		Source:         sourceName,
		StartingBranch: req.Branch,
	})
	if createErr != nil {
		s.endFailedReservation(ctx, reservation.ID, item.ID, createErr)
		s.recordAPIFailure(createErr)
		if createdBranch != "" {
			return none, fmt.Errorf("jules: creating session (branch %s was created; retrying reuses it): %w", createdBranch, createErr)
		}
		return none, fmt.Errorf("jules: creating session: %w", createErr)
	}

	sessionUUID := domain.JulesSessionUUIDPrefix + string(julesSession.Name)
	if err := s.storage.UpdateItemSessionSessionUUID(ctx, reservation.ID, sessionUUID); err != nil {
		return none, fmt.Errorf("jules: recording session name: %w", err)
	}

	log.Info("jules session created", "item_id", item.ID, "jules_session", string(julesSession.Name), "item_session_id", reservation.ID)

	if err := s.startItem(ctx, item); err != nil {
		return none, err
	}

	if s.usage != nil {
		s.usage.IncSessionDispatched()
	}
	return JulesDispatchResult{SessionName: julesSession.Name, CreatedBranch: createdBranch}, nil
}

// checkBlockers is the same storage-backed blocker check every other
// single-item transition uses.
func (s *JulesDispatchService) checkBlockers(ctx context.Context, itemID string) error {
	hasBlockers, err := s.transitionGuard.HasUnresolvedBlockers(ctx, itemID)
	if err != nil {
		return fmt.Errorf("jules: checking blockers for item %s: %w", itemID, err)
	}
	if hasBlockers {
		return fmt.Errorf("jules: item %s has unresolved blockers: %w", itemID, domain.ErrUnresolvedBlockers)
	}
	return nil
}

// startItem moves item to in_progress. An in_progress item (a re-dispatch after
// local work) is already there. Callers have passed checkBlockers.
func (s *JulesDispatchService) startItem(ctx context.Context, item *backlogdto.BacklogItemData) error {
	if item.Status == string(domain.BacklogStatusInProgress) {
		return nil
	}
	precondition := &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusReady)}
	if _, err := s.transitionGuard.TransitionWithGuard(ctx, item, domain.BacklogStatusInProgress, precondition, instance.TriggeredByUser, false); err != nil {
		return fmt.Errorf("jules: transitioning item %s to in_progress: %w", item.ID, err)
	}
	return nil
}

// recheckAfterBranch re-reads the item and re-runs the guards that could have
// changed during the GitHub calls, spend caps included.
func (s *JulesDispatchService) recheckAfterBranch(ctx context.Context, before *backlogdto.BacklogItemData) (*backlogdto.BacklogItemData, error) {
	itemID := before.ID
	item, err := s.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("jules: re-reading item %s: %w", itemID, err)
	}
	if item.RepoPath != before.RepoPath {
		return nil, fmt.Errorf("%w: the item's repository changed during dispatch", ErrJulesItemNotStartable)
	}
	if err := s.checkEgressConsent(item); err != nil {
		return nil, err
	}
	if err := s.checkBlockers(ctx, itemID); err != nil {
		return nil, err
	}
	if err := s.transitionGuard.CheckStartable(ctx, item); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrJulesItemNotStartable, err)
	}
	openSessions, err := s.storage.ListOpenJulesItemSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("jules: listing open sessions: %w", err)
	}
	return item, s.checkSpendGuards(ctx, openSessions)
}

// ensureBranch creates branch on GitHub and returns it, or "" if it was
// already there.
func (s *JulesDispatchService) ensureBranch(ctx context.Context, ref githubpkg.RepoRef, branch jules.GitHubBranchRef) (jules.GitHubBranchRef, error) {
	// sources.Resolve ignores the host, so a GHE repo could match a same-named
	// github.com source and get a branch Jules never reads.
	if !domain.IsGitHubCom(ref.Host()) {
		return "", fmt.Errorf("jules: %s is not on github.com: %w", ref.String(), jules.ErrJulesSourceNotRegistered)
	}
	ctx, cancel := context.WithTimeout(ctx, branchCreateTimeout)
	defer cancel()
	created, err := s.createBranch(ctx, ref, string(branch))
	if errors.Is(err, githubpkg.ErrRefWriteDenied) {
		log.Warn("jules: branch creation denied", "repo", ref.String(), "branch", string(branch), "error", err)
		return "", ErrJulesBranchWriteDenied
	}
	if err != nil {
		log.Warn("jules: branch creation failed", "repo", ref.String(), "branch", string(branch), "error", err)
		return "", fmt.Errorf("jules: creating branch %s: %w", branch, err)
	}
	if !created {
		return "", nil
	}
	log.Info("jules branch created", "repo", ref.String(), "branch", string(branch))
	return branch, nil
}

// recordAPIFailure classifies a failed Jules API call (Task 4.1.1a) into
// jules.api.rate_limited (429) vs jules.api.error (everything else), mirroring
// the same classification sessionjules.JulesSessionPoller applies to poll errors.
func (s *JulesDispatchService) recordAPIFailure(err error) {
	if s.usage == nil {
		return
	}
	if errors.Is(err, jules.ErrJulesRateLimited) {
		s.usage.IncAPIRateLimited()
		return
	}
	s.usage.IncAPIError()
}

// endFailedReservation ends a reservation row whose CreateSession call
// failed, so no orphan claim is left behind, and appends a visible progress
// note so the failure shows up in the UI rather than silently (per
// feedback_document_ai_decisions_in_edge_cases). Best-effort: a failure to
// record the failure is logged, not propagated — the caller already has a
// createErr to return.
func (s *JulesDispatchService) endFailedReservation(ctx context.Context, itemSessionID, itemID string, createErr error) {
	if endErr := s.storage.UpdateItemSessionEndedWithReason(ctx, itemSessionID, time.Now(), "dispatch_failed"); endErr != nil { //nolint:silenttransition the progress note below surfaces the failed dispatch
		log.WarningLog().Printf("[JulesDispatchService] failed to end orphaned reservation item_session=%s: %v", itemSessionID, endErr)
	}
	note := fmt.Sprintf("Jules dispatch failed: %v", createErr)
	if noteErr := s.storage.AppendProgressNote(ctx, itemID, -1, note, "blocked"); noteErr != nil {
		log.WarningLog().Printf("[JulesDispatchService] failed to append dispatch-failure note item=%s: %v", itemID, noteErr)
	}
}

// checkEgressConsent is a pure, read-only membership check — it has no code
// path that can write to cfg.Jules.EgressAcknowledgedRepos (Story 2.2.3's
// pre-mortem P1 #3 redesign). Deliberately takes no request-shaped argument,
// so it structurally cannot read a caller-supplied consent flag.
//
// Checks, in order: Enabled, then repo membership. "Key resolvable" (Risk
// Control's third AND condition) is not re-probed here — JulesDispatchService
// is deliberately not given a credential-source dependency (see
// julesSessionCreator's narrow, CreateSession-only shape); an unresolvable
// key surfaces from the real *jules.Client at the CreateSession call itself
// (classifyJulesResponse maps a 401/403 to jules.ErrJulesNotConfigured).
func (s *JulesDispatchService) checkEgressConsent(item *backlogdto.BacklogItemData) error {
	var cfg *config.Config
	if s.cfgFn != nil {
		cfg = s.cfgFn()
	}
	if cfg == nil || !cfg.Jules.Enabled {
		return fmt.Errorf("jules dispatch is not enabled: %w", jules.ErrJulesNotConfigured)
	}
	for _, acked := range cfg.Jules.EgressAcknowledgedRepos {
		if acked == item.RepoPath {
			return nil
		}
	}
	display := item.RepoPath
	if ref, err := resolveJulesOwnerRepo(item.RepoPath); err == nil {
		display = ref.String()
	}
	return fmt.Errorf(
		"the contents of %s have not been acknowledged for Jules dispatch — dispatching would send its contents to Google's cloud VM to run this session; confirm this in the Jules dispatch dialog before continuing: %w",
		display, ErrJulesEgressNotAcknowledged,
	)
}

func spendRejectionReason(err error) string {
	if errors.Is(err, errJulesDailyCapReached) {
		return "daily_cap"
	}
	return "concurrency_cap"
}

// checkSpendGuards enforces the concurrency ceiling and daily cap before any
// billed call (Story 2.2.2). openSessions is the slice DispatchToJules
// already fetched for the persisted-duplicate check (Task 2.2.1b step 2),
// reused here for the concurrency count instead of a second
// ListOpenJulesItemSessions call.
func (s *JulesDispatchService) checkSpendGuards(ctx context.Context, openSessions []backlogdto.ItemSessionBacklogEntry) error {
	var cfg *config.Config
	if s.cfgFn != nil {
		cfg = s.cfgFn()
	}
	limit := cfg.MaxConcurrentJulesSessionsOrDefault()
	if len(openSessions) >= limit {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%w: %d Jules sessions are already running (limit %d)", errJulesConcurrencyCapReached, len(openSessions), limit))
	}

	dailyLimit := cfg.MaxJulesSessionsPerDayOrDefault()
	since := time.Now().Add(-24 * time.Hour)
	count, err := s.storage.CountJulesItemSessionsSince(ctx, since)
	if err != nil {
		return fmt.Errorf("jules: counting sessions dispatched in the last 24h: %w", err)
	}
	if count >= dailyLimit {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%w: %d Jules sessions have already been dispatched in the last 24 hours (limit %d)", errJulesDailyCapReached, count, dailyLimit))
	}
	return nil
}

// resolveJulesOwnerRepo resolves repoPath's GitHub owner/repo from its git
// remote — the same github.GetOwnerRepoFromRemote helper
// defaultOrphanedPRFinder/defaultPRByNumberFinder already use for this exact
// purpose (session/backlog_lifecycle_pr.go).
func resolveJulesOwnerRepo(repoPath string) (githubpkg.RepoRef, error) {
	ghHosts := config.LoadConfig().GetGitHubEnterpriseHosts()
	enterpriseHosts := make([]string, 0, len(ghHosts))
	for _, h := range ghHosts {
		enterpriseHosts = append(enterpriseHosts, h.Host)
	}
	// A GitHub URL (e.g. the settings panel's test-connection field) has no
	// local git remote to read; parse it directly.
	if parsed, perr := repopath.ParseGitHubURLWithHosts(repoPath, enterpriseHosts); perr == nil {
		return githubpkg.NewRepoRefWithHost(parsed.Owner, parsed.Repo, parsed.Host)
	}
	ref, err := githubpkg.GetOwnerRepoFromRemote(repoPath, enterpriseHosts)
	if err != nil {
		return githubpkg.RepoRef{}, fmt.Errorf("resolving GitHub owner/repo for %s: %w", repoPath, err)
	}
	if !ref.IsValid() {
		return githubpkg.RepoRef{}, fmt.Errorf("could not resolve a GitHub owner/repo from the git remote at %s", repoPath)
	}
	return ref, nil
}

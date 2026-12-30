package backlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/backlog/stuck"
	"github.com/tstapler/stapler-squad/session/backlogstore"
	"github.com/tstapler/stapler-squad/session/conflictretry"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/markerstore"
	"github.com/tstapler/stapler-squad/session/prset"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/terminalstate"
)

// ErrPRFixPromptHeld means the fix context did not reach the active session, so
// its feedback must not be marked addressed.
var ErrPRFixPromptHeld = errors.New("PR fix prompt held")

// PRFixSpawner can reopen a pr_pending item for rework when CI checks fail or
// reviewers request changes. The fixContext string contains a summary of the
// failures/comments to pass as context to the new work session.
type PRFixSpawner interface {
	AutoReopenForPRFix(ctx context.Context, itemID string, fixContext string) error
	// HasActiveWorkSession resolves itemID's current active work session, if
	// any (nil if none). Side-effect-free. Returning the resolved session
	// itself — not just a bool — lets remediatePRFixWithBackoffGate pass it
	// into AutoReopenForPRFixWithKnownSession so the backoff-bypass decision
	// and the steer-vs-spawn decision share one observation of mutable
	// state instead of two independent reads (TOCTOU: the session could end
	// between two separate queries).
	HasActiveWorkSession(ctx context.Context, itemID string) (*backlogdto.ItemSessionSummary, error)
	// AutoReopenForPRFixWithKnownSession behaves like AutoReopenForPRFix,
	// except knownActive (from a prior HasActiveWorkSession call in the same
	// tick) is trusted as a floor on activity: if a fresh internal check no
	// longer finds an active session, knownActive still prevents the spawn
	// branch from firing.
	AutoReopenForPRFixWithKnownSession(ctx context.Context, itemID, fixContext string, knownActive *backlogdto.ItemSessionSummary) error
}

// OneShotShipRunner runs a one-shot LLM prompt against a session's worktree,
// returning the PR URL the prompt produced (or "" if none was found in its
// output). Defined here — the consumer — per this repo's anti-interface-
// pollution convention (the `interface-pollution-checklist` skill);
// *services.SessionService satisfies it via RunOneShotForSession, wired in
// production via SetOneShotShipRunner from server/dependencies.go. Mirrors
// steer.PRRunner (server/services/backlogsvc/steer/ship.go), which the same
// method also satisfies for the manual "Ship PR" self-service action —
// intentionally not shared/exported from that package, since importing it
// here would pull server/services (which imports this package) into an
// import cycle.
//
// Used by shipViaAgentOrFallback to close the gap flagged in PR #189's
// "deliberately out of scope" section: when the work session that earned a
// PASS verdict has already exited, the only PR-creation mechanism available
// was pushAndCreatePR's mechanical `git push` + `gh pr create` — no CI
// reaction, no merge-conflict resolution. RunOneShotForSession lets us run
// the same agent-driven ship flow a still-live session would have run itself
// (see /backlog/ship's ship.md, which drives /github:pr-ship) as a headless
// one-shot against the ended session's worktree — it only needs the
// session's Instance/worktree to still be resolvable, not a live tmux
// process (see RunOneShot's use of findInstance + GetEffectiveRootDir).
type OneShotShipRunner interface {
	RunOneShotForSession(ctx context.Context, sessionID, prompt string, timeoutSeconds int32) (string, error)
}

// agentShipPrompt is the one-shot prompt used by shipViaAgentOrFallback.
// Deliberately NOT the same literal as steer.shipPRPrompt
// (server/services/backlogsvc/steer/ship.go) — that prompt is a plain-English
// "create a PR" ask with no conflict-resolution or CI-reaction instructions,
// fine for its own use case (a human clicking "Ship PR" on a review-status
// item that hasn't necessarily finished /backlog/review's protocol). Here we
// are resuming exactly the step a still-live work session would have taken
// next per taskProtocolBlock rules 8-9 (PASS -> run /backlog/ship), so we
// invoke that same slash command directly: WriteSlashCommands
// (session/backlog_commands.go) already wrote ship.md into this worktree at
// session-spawn time. CleanupSlashCommands does now also run from
// cleanupItemWorktreesExcept (server/services/backlog_service.go), but that
// path excludes worktrees with a live/EndedAt==nil work session, so ship.md
// is still present here. ship.md's own instructions run
// /github:pr-ship (local CI, code review, remote CI, and actual
// merge-conflict resolution — the whole reason this path was added) and
// already special-case "review already returned PASS" by skipping the
// redundant re-review step, exactly matching the state we call this in.
const agentShipPrompt = "/backlog/ship"

// oneShotShipTimeoutSeconds bounds shipViaAgentOrFallback's one-shot call.
// Set to the RunOneShot handler's own hard ceiling (server/services/
// session_service.go clamps TimeoutSeconds to max 1800s) rather than
// TriggerShipPR's shorter 900s: /github:pr-ship does more work than
// steer.shipPRPrompt's plain PR-creation ask (it also waits on CI and
// resolves merge conflicts), so it needs more headroom, and this path runs
// unattended — there's no human waiting on an RPC response to bound it.
const oneShotShipTimeoutSeconds = 1800

// prPendingChecker is the subset of GitWorktree's PR-status behavior that
// ReconcilePRPending depends on. Defined here (the consumer) rather than in
// package git, scoped to exactly what's called.
type prPendingChecker interface {
	IsPRMerged(ctx context.Context, prNumber int) (bool, error)
	GetPRStatus(ctx context.Context, prNumber int) (*git.PRStatus, error)
	ClosePR(ctx context.Context, prNumber int, comment string) error
}

// prCreator is the subset of GitWorktree's push/PR-creation behavior that
// pushAndCreatePR depends on. Defined here (the consumer), scoped to exactly
// what's called, mirroring prPendingChecker above.
type prCreator interface {
	CommitChanges(commitMessage string) error
	PushBranch() error
	CreatePR(opts git.PRCreateOptions) (prURL string, prNumber int, err error)
	EnablePRAutoMerge(ctx context.Context, prNumber int) error
	RequestCopilotReview(ctx context.Context, prNumber int) error
	HasCommitsAheadOfMain(mainBranch string) (bool, error)
}

// defaultPRCreatorFactory constructs the push/PR-creation client for a given
// worktree. This is the production default installed by newListenerBase;
// SetPRCreatorFactory overrides it in tests.
func defaultPRCreatorFactory(repoPath, worktreePath, sessionName, branchName, baseCommitSHA string) prCreator {
	return git.NewGitWorktreeFromStorage(repoPath, worktreePath, sessionName, branchName, baseCommitSHA)
}

// defaultPRPendingCheckerFactory constructs the PR-status checker for a PR
// tracked from repoPath; prURL, when parseable, names the repo to query. This is the production default installed by newListenerBase;
// SetPRPendingCheckerFactory overrides it in tests.
func defaultPRPendingCheckerFactory(repoPath, prURL string) prPendingChecker {
	g := git.NewGitWorktreeFromStorage(repoPath, repoPath, "", "", "")
	if ref, ok := repopath.PRURLRepo(prURL); ok {
		g.SetGHRepo(ref.GHArg())
	}
	return g
}

// defaultOrphanedPRFinder resolves repoPath's GitHub owner/repo from its git
// remote, then looks up an existing PR for branch. Returns github.ErrNoPR
// unchanged when no PR exists — see reconcileOrphanedAgentPRs, which treats
// that as "no match yet", not a failure.
func defaultOrphanedPRFinder(ctx context.Context, repoPath, branch string) (*github.PRInfo, error) {
	ref, err := github.GetOwnerRepoFromRemote(repoPath, repopath.EnterpriseHostsForRemoteParsing())
	if err != nil {
		return nil, err
	}
	if !ref.IsValid() {
		return nil, fmt.Errorf("could not resolve a GitHub owner/repo from the git remote at %s", repoPath)
	}
	return github.GetPRForBranch(ctx, ref, branch)
}

// defaultPRByNumberFinder resolves the PR's repo (see repopath.ResolvePRRepo),
// then looks up prNumber directly (immutable-number-keyed, not
// branch-name-keyed — see github.GetPRByNumber's doc comment). This is the
// production default installed by newListenerBase for
// verifyPRBelongsToItem's live-GitHub re-check.
func defaultPRByNumberFinder(ctx context.Context, repoPath, prURL string, prNumber int) (*github.PRInfo, error) {
	ref, err := repopath.ResolvePRRepo(prURL, repoPath)
	if err != nil {
		return nil, err
	}
	if !ref.IsValid() {
		return nil, fmt.Errorf("could not resolve a GitHub owner/repo from the git remote at %s", repoPath)
	}
	return github.GetPRByNumber(ctx, ref, prNumber)
}

// reconcilePRPendingWithoutPRItems is the pr_pending_no_pr detector (BUG-040):
// flags any item stuck in pr_pending status with no PR reference at all
// (pr_number == 0). This shape is otherwise structurally invisible: every
// downstream reconciler, including ReconcilePRPending itself, is gated by
// FindPRPendingItems' PrNumberGT(0) filter, so an item that reaches pr_pending
// with pr_number still 0 has nothing left in this codebase that will ever
// touch it again. Two write-ordering bugs that produced exactly this shape —
// pushAndCreatePR's best-effort field persist, and ReconcilePRPending's
// closed-PR branch clearing fields before confirming a reopen succeeded —
// were found and fixed alongside this detector; this function is the
// structural backstop so any *future* mistake with the same shape is still
// visible and retryable from /unfinished instead of a silent permanent
// stall. Detection + notification only: there is no known-safe automated
// remediation here (the item's PR history is gone), so unlike most other
// reasons this one has no wired TriggerRemediationNow action — a human has
// to decide whether to push a fresh PR or investigate further. Best-effort:
// query/notify failures are logged, never returned.
func (l *BacklogLifecycleListener) reconcilePRPendingWithoutPRItems(ctx context.Context, er *session.EntRepository) {
	items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{
		Statuses: []string{string(domain.BacklogStatusPRPending)},
	})
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcilePRPendingWithoutPRItems list error: %v", err)
		return
	}

	for _, item := range items {
		if l.itemHasPRReference(ctx, er, item) {
			continue
		}

		applied, markErr := er.MarkStuck(ctx, item.ID, domain.StuckReasonPRPendingNoPR, domain.BacklogStatusPRPending,
			"item is pr_pending but has no PR reference (pr_number=0) — every downstream reconciler requires PrNumber, so this item is otherwise invisible and permanently stuck")
		if markErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcilePRPendingWithoutPRItems MarkStuck item=%s: %v", item.ID, markErr)
			continue
		}
		if !applied {
			continue
		}
		rows, findErr := er.FindOpenStuckStates(ctx)
		if findErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcilePRPendingWithoutPRItems FindOpenStuckStates item=%s: %v", item.ID, findErr)
			continue
		}
		row, ok := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonPRPendingNoPR)
		if !ok || row.NotifiedAt != nil {
			continue
		}

		log.WarningLog().Printf("[BacklogLifecycle] item %s is pr_pending with no PR reference", item.ID)
		l.notify(item.ID,
			"Backlog item stuck: pr_pending with no PR",
			fmt.Sprintf("%s — this item is marked pr_pending but has no PR number or URL on record, so it cannot be polled or auto-recovered. Use /unfinished to retry it manually.", item.Title),
			8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			true, true, // urgent, important — cannot be auto-recovered, needs manual retry
		)
		if _, notifyErr := er.MarkStuckNotified(ctx, item.ID, domain.StuckReasonPRPendingNoPR); notifyErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcilePRPendingWithoutPRItems MarkStuckNotified item=%s: %v", item.ID, notifyErr)
		}
	}
	// No resolve pass needed here: selfHealStuck (status-anchored) clears this
	// reason once the item leaves 'pr_pending' (successfully reopened for a
	// fresh attempt, or manually recovered).
}

// itemHasPRReference reports whether the pr_pending item has any PR. Flag off it
// is the stored number; with reader:backlog the condition is the derived set being
// empty, and a failed read counts as "has one" so a transient error never raises
// a false stuck alert.
func (l *BacklogLifecycleListener) itemHasPRReference(ctx context.Context, er *session.EntRepository, item backlogdto.BacklogItemData) bool {
	if !l.backlogReaderEnabled() {
		return item.PrNumber != 0
	}
	prs, err := er.ItemPRsByID(ctx, item.ID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcilePRPendingWithoutPRItems ItemPRs item=%s: %v", item.ID, err)
		return true
	}
	return len(prs) > 0
}

// reconcileOrphanedAgentPRs is the Epic 3.2 reconciliation backstop from "PR
// Metadata Capture Fix" (project_plans/backlog-agent-communication): an agent
// driving its own shipping via /backlog:ship -> gh pr create can crash or be
// killed after the PR genuinely exists on GitHub but before it ever calls
// report_pr_created (Epic 3.1, server/mcp/backlogtools/tools_backlog.go) to report it
// back. Without this sweep such an item is invisible forever: it sits in
// review with pr_number==0, and — unlike reconcilePRPendingWithoutPRItems'
// BUG-040 case — there is no dedicated StuckReason for "review, no PR
// recorded, but GitHub actually has one": StuckReasonAbandonedReview already
// covers "review, no PR, no session, genuinely nothing shipped", so this is
// deliberately a backstop that self-heals immediately on a match, not a new
// StuckReason/human-visible flag (see ADR-001 and this project's plan.md,
// Epic 3.2's own scope note).
//
// Deliberately narrow: only items in review status, with no PR reference
// recorded yet (pr_number == 0 — the cheap in-process filter applied before
// any GitHub API call). An item with a live work/review session (hasActiveSession)
// is left alone unless its PR already merged; its own normal flow will
// eventually report or create an open PR. On a match, reuses
// SetBacklogItemPRAndTransition (Epic 3.1's own primary-write path,
// session/storage.go) — no duplicate PR-field-writing logic. On no match (no
// open PR yet for the item's branch), this is an expected no-op, retried
// next tick. Best-effort: query/GitHub failures are logged, never returned —
// same discipline as every other detector in this sweep.
func (l *BacklogLifecycleListener) reconcileOrphanedAgentPRs(ctx context.Context, er *session.EntRepository) {
	items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{
		Statuses: []string{string(domain.BacklogStatusReview)},
	})
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileOrphanedAgentPRs list error: %v", err)
		return
	}

	for _, item := range items {
		if item.PrNumber != 0 || item.RepoPath == "" {
			continue
		}
		// The write is itself denied-and-retried; skipping saves the per-tick GitHub lookup.
		if l.heldByTransitionDenial(ctx, &item, "orphaned_agent_pr") {
			continue
		}

		sessions, sessErr := l.storage.ListItemSessions(ctx, item.ID)
		if sessErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileOrphanedAgentPRs ListItemSessions item=%s: %v", item.ID, sessErr)
			continue
		}
		// A live (typically idle) work session must not hide a PR that already merged (R2); it only
		// defers the open-PR case below, where its own flow may still report the PR itself.
		active := hasActiveSession(sessions)

		// ListItemSessions orders ascending by CreatedAt — keep overwriting so
		// this ends up holding the most recent work session, mirroring
		// mostRecentWorkCommitShippedToMain's identical pattern above.
		var lastWorkSessionUUID string
		for _, is := range sessions {
			if is.Role == instance.SessionRoleWork {
				lastWorkSessionUUID = is.SessionUUID
			}
		}
		if lastWorkSessionUUID == "" {
			continue // never had a work session — nothing could have shipped a PR
		}
		wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWorkSessionUUID)
		if wtErr != nil || wt.BranchName == "" {
			continue
		}

		// NOTE: this still looks up by branch name (github.GetPRForBranch via getOrphanedPRFinder), so it has the same blind spot report_pr_created had before the number-keyed fix in tools_github.go's VerifyPRMatchesBranch — a PR opened from a fallback branch is invisible here too. Not fixed here (out of scope per project_plans/report-pr-created-branch-mismatch/requirements.md); a future fast-follow could reuse VerifyPRMatchesBranch/GetPRByNumber's shape.
		info, prErr := l.getOrphanedPRFinder()(ctx, item.RepoPath, wt.BranchName)
		if prErr != nil {
			if !errors.Is(prErr, github.ErrNoPR) {
				log.DebugLog().Printf("[BacklogLifecycle] reconcileOrphanedAgentPRs GetPRForBranch item=%s branch=%s: %v", item.ID, wt.BranchName, prErr)
			}
			continue // no PR yet (or a transient lookup failure) — retried next tick
		}
		// A merged PR is recorded too: review->pr_pending, after which ReconcilePRPending re-verifies the
		// branch and moves the item to done. A closed (unmerged) PR is not this backstop's concern.
		if info.State != github.PRStateMerged && (active || info.State != github.PRStateOpen) {
			continue
		}

		summary := fmt.Sprintf("Reconciliation backstop: found an existing %s PR #%d for this item's branch %q with no report_pr_created call on record.", info.State, info.Number, wt.BranchName)
		// nil guard: this reconciler only ever lists review-status items
		// (filter above), so it never hits the reassignment path.
		if setErr := l.recordOrphanedAgentPR(ctx, item.ID, info, summary); setErr != nil {
			if domain.IsGateDenial(setErr) || errors.Is(setErr, domain.ErrPreconditionFailed) {
				log.Debug("[BacklogLifecycle] reconcileOrphanedAgentPRs: PR association skipped, retried next tick", "item", item.ID, "pr", info.Number, "error", setErr)
				continue
			}
			log.WarningLog().Printf("[BacklogLifecycle] reconcileOrphanedAgentPRs SetBacklogItemPRAndTransition item=%s pr=%d: %v", item.ID, info.Number, setErr)
			continue
		}
		log.InfoLog().Printf("[BacklogLifecycle] reconcileOrphanedAgentPRs item=%s → pr_pending (recovered PR #%d %s, never reported)", item.ID, info.Number, info.HTMLURL)
	}
}

// recordOrphanedAgentPR records the recovered PR and moves the item
// review->pr_pending through the gate. It re-reads the item so the gate decides
// on its full status history; the list read the caller holds carries none. It
// passes no reassignment guard because the caller lists review items only.
func (l *BacklogLifecycleListener) recordOrphanedAgentPR(ctx context.Context, itemID string, info *github.PRInfo, summary string) error {
	observed, err := l.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		return err
	}
	if observed.Status != string(domain.BacklogStatusReview) {
		return fmt.Errorf("%w: item %s is %q, not review", domain.ErrPreconditionFailed, itemID, observed.Status)
	}
	return l.storage.GatedSetPRAndTransition(ctx,
		backlogdto.TransitionRequest{Caller: domain.CallerOrphanedAgentPR, ItemID: itemID, Observed: observed, TriggeredBy: instance.TriggeredBySystem},
		backlogdto.PRAssociation{URL: info.HTMLURL, Number: info.Number, Summary: summary, Source: domain.AttachSourcePRCreationService})
}

// mostRecentWorkCommitShippedToMain finds itemID's most recent work session
// and reports whether its current tip commit (resolveLatestWorkCommit, NOT
// the session's stale LastCommitSha field — see that function's doc comment)
// has landed on bounceMainBranch. Mirrors BacklogService.isCodeShippedToMain's
// "keep overwriting while scanning ascending-by-CreatedAt" pattern
// (server/services/backlog_service_lifecycle.go) for finding the most recent
// work session, but — unlike that method — deliberately does NOT treat "no
// commit resolvable" as shipped: isCodeShippedToMain's caller uses it as a
// block-a-transition guard, where "nothing to verify" should not block; this
// caller uses it as a fire-a-transition trigger, where "nothing to verify"
// must never fire one. Returns ("", false) when there is no work session or
// no commit could be resolved for it.
func (l *BacklogLifecycleListener) mostRecentWorkCommitShippedToMain(ctx context.Context, itemID, repoPath string) (sha string, shipped bool) {
	itemSessions, err := l.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] mostRecentWorkCommitShippedToMain ListItemSessions item=%s: %v", itemID, err)
		return "", false
	}
	var lastWork *backlogdto.ItemSessionSummary
	for i := range itemSessions {
		// ListItemSessions orders ascending by CreatedAt — keep overwriting so
		// this ends up holding the *most recent* work session.
		if itemSessions[i].Role == instance.SessionRoleWork {
			lastWork = &itemSessions[i]
		}
	}
	if lastWork == nil {
		return "", false // no work session ever ran — nothing to confirm shipped
	}
	sha = l.resolveLatestWorkCommit(ctx, lastWork.SessionUUID, repoPath)
	if sha == "" {
		return "", false // nothing resolvable — nothing to confirm shipped
	}
	// A freshly spawned worktree's HEAD is, by construction, its own base
	// commit until the agent makes its first commit — and a base commit is
	// always an ancestor of main (that is literally where the branch came
	// from), so the IsCommitOnMain check below would trivially return true
	// here even though zero work has happened yet. Confirmed live 2026-07-22:
	// item e1fb6825, spawned 55 seconds earlier with zero commits, was
	// auto-marked done citing its own base commit as "shipped to main
	// without a PR" — the same false-positive shape resolveLatestWorkCommit's
	// doc comment already fixed for the *stale-field* case (2026-07-21), but
	// not for a live-resolved SHA that happens to equal its own base. Guard
	// explicitly: on a distinct feature branch, sha == base means no new
	// commits exist yet, so there's nothing to have shipped. Scoped to
	// non-main branches only — a work session whose branch IS bounceMainBranch
	// (work committed directly to main, no separate feature branch ever used)
	// legitimately has sha == base == "shipped" by construction; that case
	// must still fall through to the IsCommitOnMain check below unchanged.
	//
	// A tip that moved off the base proves nothing either: `git merge main`
	// fast-forwards an untouched branch onto main's tip. So the session must
	// also have authored a commit leading to it (authoredWorkAt, below).
	defaultBranch := git.ResolveDefaultBranchName(repoPath)
	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWork.SessionUUID)
	onBranch := wtErr == nil && wt.BranchName != defaultBranch
	if onBranch && sha == wt.BaseCommitSHA {
		return sha, false // no new commits yet on this branch — nothing to have shipped
	}
	onMain, mainErr := git.IsCommitOnMain(repoPath, defaultBranch, sha)
	if mainErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] mostRecentWorkCommitShippedToMain IsCommitOnMain item=%s sha=%s: %v", itemID, sha, mainErr)
		return sha, false
	}
	// After IsCommitOnMain, whose fetch brings origin's default branch up to date.
	if onMain && onBranch && !l.authoredWorkAt(ctx, repoPath, itemID, itemSessions, lastWork, sha) {
		return sha, false
	}
	return sha, onMain
}

// backlogItemLink returns the web-UI link to itemID's detail view (see
// web-app/src/components/backlog/BacklogItemPanel.tsx's `/backlog?item=`
// href) on the instance at baseURL.
func backlogItemLink(baseURL, itemID string) string {
	return baseURL + "/backlog?item=" + itemID
}

// NonLoopbackBaseURL returns raw (trailing slash trimmed) if it is an absolute
// http(s) URL whose host is not a loopback or unspecified address, else "".
// A loopback link clicked from another machine opens that machine's own
// instance rather than the one that created the PR, so it is never emitted.
func NonLoopbackBaseURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	if host := strings.ToLower(u.Hostname()); host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return ""
	}
	return raw
}

// PRFooterOrigin identifies the Stapler Squad instance that created a PR, so
// the owner can tell from any machine which instance and backlog item a PR
// belongs to. Every field may be empty when unknown.
type PRFooterOrigin struct {
	// BaseURL is a non-loopback http(s) address of the instance's web UI.
	BaseURL string
	// HostID is the instance's opaque host identity.
	HostID hostclaim.HostID
	// Hostname is the name peers can use for this instance in an ssq:// link.
	Hostname string
}

// prFooter renders the PR-body footer. It always names the item; when a
// non-loopback BaseURL is known it leads with a clickable https link,
// otherwise with the plain item ID. The provenance block (marker, ssq:// link
// and host ID) matches FormatPRProvenanceComment, so ParsePRProvenanceComment
// can read it back.
func prFooter(origin PRFooterOrigin, item *backlogdto.BacklogItemData) string {
	var sb strings.Builder
	if origin.BaseURL != "" {
		fmt.Fprintf(&sb, "Backlog item: %s (ID %s)\n", backlogItemLink(origin.BaseURL, item.ID), item.ID)
	} else {
		fmt.Fprintf(&sb, "Backlog item: %s\n", item.ID)
	}
	host := origin.Hostname
	if host == "" {
		host = origin.HostID.String()
	}
	if host != "" && origin.HostID.String() != "" {
		sb.WriteString(session.FormatPRProvenanceComment(origin.HostID, "ssq://"+host+session.BacklogItemDeepLinkPath(item)))
	}
	return sb.String()
}

// appendBacklogFooter returns the LLM-drafted body with exactly one trailing
// newline, followed by the item footer.
func appendBacklogFooter(drafted string, origin PRFooterOrigin, item *backlogdto.BacklogItemData, prRemoteURL string) string {
	body := strings.TrimRight(drafted, "\n") + "\n\n"
	if line := pipeline.ClosingKeywordWithRepo(item.ExternalURL, prRemoteURL); line != "" {
		body += line + "\n\n"
	}
	return body + prFooter(origin, item)
}

// buildFallbackPRBody composes a PR body from the backlog item's own data —
// used when no headless pool is configured, GetGitDiff fails, or
// headless.DraftPRDescription errors out. Previously this fallback was a bare
// "Automated PR for backlog item: X\n\nItem ID: Y" one-liner (see PRs #147/#148
// on this repo), which explains nothing about why the change was made and gives
// a reviewer no verification checklist. Description ties the PR back to the
// item's own problem statement (the "why"); the item's acceptance criteria
// double as a test plan checklist since they are the only verification steps
// this code path has available without an LLM call.
func buildFallbackPRBody(item *backlogdto.BacklogItemData, origin PRFooterOrigin, prRemoteURL string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## Summary\n%s\n", domain.SanitizeField(item.Description, 1000))
	if line := pipeline.ClosingKeywordWithRepo(item.ExternalURL, prRemoteURL); line != "" {
		fmt.Fprintf(&sb, "\n%s\n", line)
	}
	sb.WriteString("\n" + prFooter(origin, item))

	if criteria, _ := domain.ParseAcCriteria(item.AcceptanceCriteria); len(criteria) > 0 {
		sb.WriteString("\n## Test plan\n")
		for _, c := range criteria {
			box := "[ ]"
			if c.Status.IsSatisfied() {
				box = "[x]"
			}
			fmt.Fprintf(&sb, "- %s %s\n", box, domain.SanitizeField(c.Text, 300))
		}
	}
	return sb.String()
}

// shipViaAgentOrFallback is handleReviewSessionExited's PASS-verdict entry
// point for shipping a PR when the work session that earned the verdict is
// no longer live to run /backlog/ship itself (or forcePush is set — see
// handleReviewSessionExited's doc comment). It tries the agent-driven path
// first — running agentShipPrompt (/backlog/ship, which drives
// /github:pr-ship: local CI, code review, remote CI, and actual
// merge-conflict resolution) as a headless one-shot via the wired
// OneShotShipRunner — and only falls back to the mechanical pushAndCreatePR
// (bare `git push` + `gh pr create`, no CI reaction, no conflict resolution)
// when that isn't available or didn't work. This mirrors the design already
// used for AutoCreatePR/TriggerShipPR-style flows: prefer the agent, keep
// the mechanical path as a backstop rather than deleting it outright, since
// pushAndCreatePR is still the right tool for attemptPushRemediation (a
// purely mechanical retry after a purely mechanical fetch+merge — no LLM
// judgment involved there) and remains a working fallback of last resort
// here when the agent-driven attempt itself fails to produce a PR (e.g. the
// session's Instance is no longer tracked live, or the one-shot call itself
// errors/times out).
//
// Deliberately does NOT special-case "no worktree at all" before trying the
// one-shot: if OneShotShipRunner is wired but there is genuinely nothing to
// point it at, RunOneShotForSession fails fast (its own findInstance lookup
// misses) and this falls through to pushAndCreatePR, which performs the
// exact same worktree-presence check it always has and reaches the exact
// same two pre-existing outcomes depending on what's actually missing:
//   - No worktree recorded in storage at all: pushAndCreatePR's
//     fallbackToDone("no worktree") transitions straight to done, unchanged
//     from before this fix (see
//     TestReconcileUnprocessedReviewVerdicts_should_applyPassVerdict_When_ReviewSessionDiedButWorkSessionStillAlive).
//   - A worktree is recorded but the directory itself is gone from disk
//     (e.g. cleanupItemWorktreesExcept already ran): the mechanical git
//     commands fail with a filesystem error, which pushAndCreatePR's
//     existing stayInReviewAndNotify path already turns into a durable
//     StuckReasonPushFailed row and an operator notification — the item
//     stays in review rather than silently becoming done, and the PASS
//     verdict is not dropped. No new StuckReason was added for this case:
//     from an operator's perspective it is the same actionable signal
//     ("PASS verdict, no PR, needs a manual look") pushAndCreatePR's push/PR
//     failures already surface, and both remediation paths are identical
//     (investigate manually, or retry).
func (l *BacklogLifecycleListener) shipViaAgentOrFallback(ctx context.Context, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) {
	if l.keptCrossRepoPR(ctx, item, is) {
		return
	}
	runner := l.getOneShotShipRunner()
	if runner == nil {
		log.InfoLog().Printf("[BacklogLifecycle] shipViaAgentOrFallback item=%s: no OneShotShipRunner wired, using mechanical push directly", item.ID)
		l.pushAndCreatePR(ctx, item, is)
		return
	}

	prURL, err := runner.RunOneShotForSession(context.WithValue(ctx, shipReportsRejection{}, true), is.SessionUUID, agentShipPrompt, oneShotShipTimeoutSeconds)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] shipViaAgentOrFallback item=%s session=%s: agent-driven ship failed (%v), falling back to mechanical push", item.ID, is.SessionUUID, err)
		l.pushAndCreatePR(ctx, item, is)
		return
	}
	if prURL == "" {
		log.WarningLog().Printf("[BacklogLifecycle] shipViaAgentOrFallback item=%s session=%s: agent-driven ship ran but produced no PR URL, falling back to mechanical push", item.ID, is.SessionUUID)
		l.pushAndCreatePR(ctx, item, is)
		return
	}

	log.InfoLog().Printf("[BacklogLifecycle] shipViaAgentOrFallback item=%s session=%s: agent shipped PR via one-shot /backlog/ship: %s", item.ID, is.SessionUUID, prURL)

	// Persist the PR fields and transition explicitly rather than relying
	// solely on the RunOneShot -> RecordPRCreatedOutOfBand side effect the
	// production *services.SessionService implementation performs as part of
	// RunOneShotForSession — that side effect only fires because
	// SessionService happens to hold a pointer back to this same listener
	// (server/dependencies.go's sessionService.SetBacklogLifecycleListener).
	// A test fake — or any future OneShotShipRunner implementation — has no
	// such obligation, so this path must be self-sufficient.
	// resolveToPRPending's transition is guarded by an ExpectedStatus
	// precondition, so if the side effect already made this transition, the
	// call below simply no-ops with a (deliberately ignored) precondition
	// error rather than double-applying anything.
	prNumber := 0
	if ref, parseErr := repopath.ParseGitHubURL(prURL); parseErr == nil {
		prNumber = ref.PRNumber
	}
	// BUG-063: prNumber<=0 (an unparseable/irrelevant prURL — e.g. the agent's
	// final output happened to mention an unrelated existing PR rather than
	// one it just created) must NOT fall through to the unconditional
	// resolveToPRPending below. Doing so was the exact mechanism that landed
	// an item in pr_pending with pr_number still 0: permanently invisible to
	// every downstream reconciler's PrNumberGT(0) filter, with nothing left
	// to retry. This mirrors the identical BUG-040 shape pushAndCreatePR was
	// already fixed for (see its own PR-field-persist-failure handling below)
	// — that fix was never propagated to this sibling call site until now.
	// We can't tell whether the agent's one-shot actually created a real PR
	// we simply failed to parse, so — like pushAndCreatePR's own persist
	// failure — the safe choice is to stay in review and let a human (or the
	// next TriggerReReview) sort it out, not silently retry PR creation and
	// risk a duplicate.
	if prNumber <= 0 {
		l.stayInReviewAndNotify(ctx, item.ID, item.Title,
			fmt.Sprintf("agent-driven ship via one-shot /backlog/ship produced an unusable PR reference (%q)", prURL),
			fmt.Errorf("could not parse a PR number from the one-shot ship output"))
		return
	}
	if accepted, checkErr := l.acceptsItemOutputPR(ctx, item, prURL, prNumber); !accepted {
		l.stayInReviewTitled(ctx, "PR not recorded", item.ID, item.Title,
			fmt.Sprintf("agent-driven ship reported %q", prURL), outputPRRejection(checkErr))
		return
	}
	if updateErr := l.storage.SetItemPRFieldsWithLink(ctx, item.ID, prURL, prNumber, domain.AttachSourcePRCreationService); updateErr != nil {
		l.stayInReviewAndNotify(ctx, item.ID, item.Title,
			fmt.Sprintf("failed to persist PR #%d fields from agent-driven ship", prNumber), updateErr)
		return
	}
	if transErr := l.resolveToPRPending(ctx, item.ID, "agent-driven ship via one-shot /backlog/ship", "shipViaAgentOrFallback"); transErr != nil {
		// May just be a harmless race with RunOneShot's own RecordPRCreatedOutOfBand
		// side effect already landing the same transition — handlePRPendingTransitionFailed
		// re-checks the item's current status before doing anything, so that case is a
		// silent no-op there. Anything else (a genuine drift) gets recovered immediately
		// if safe, or picked up by the next reconcileDriftedPRItems tick.
		l.handlePRPendingTransitionFailed(ctx, item.ID, "shipViaAgentOrFallback", transErr)
	}
}

// pushAndCreatePR commits any dirty state, pushes the branch, creates a GitHub PR,
// stores the PR URL and number on the item, then transitions to pr_pending.
// Falls back to a direct done transition only when there was genuinely nothing to
// ship (no worktree). If code was committed but push/PR-creation fails, the item
// stays in review and a notification is published — see stayInReviewAndNotify.
// Used both as shipViaAgentOrFallback's mechanical backstop (agent-driven ship
// unavailable or failed) and directly by attemptPushRemediation (a push retry
// after a purely mechanical fetch+merge — no LLM judgment needed there, so it
// skips shipViaAgentOrFallback and calls this directly).
func (l *BacklogLifecycleListener) pushAndCreatePR(ctx context.Context, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) {
	fallbackToDone := func(reason string) {
		log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s falling back to done: %s", item.ID, reason)
		// No status precondition: item may be at review or ready depending on when
		// the PASS verdict was delivered relative to other transitions.
		if _, transErr := l.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
			Caller: domain.CallerPushCreatePRFallback, ItemID: item.ID, To: domain.BacklogStatusDone, TriggeredBy: instance.TriggeredBySystem,
		}); transErr != nil {
			logSystemTransitionFailure("pushAndCreatePR fallback done", item.ID, domain.BacklogStatusDone, transErr)
			if errors.Is(transErr, domain.ErrPreconditionFailed) {
				return // a concurrent mover changed the status; the next tick re-evaluates
			}
			l.reportFailedDoneFallback(ctx, item, reason, transErr)
			return
		}
		l.cleanupTerminalItemSync(ctx, item.ID)
	}

	if l.keptCrossRepoPR(ctx, item, is) {
		return
	}

	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, is.SessionUUID)
	if wtErr != nil || wt.WorktreePath == "" {
		fallbackToDone("no worktree")
		return
	}

	g := l.getPRCreatorFactory()(wt.RepoPath, wt.WorktreePath, wt.SessionName, wt.BranchName, wt.BaseCommitSHA)

	// Commit any remaining dirty state.
	if commitErr := g.CommitChanges(prePRCommitMessage(item.Title)); commitErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR commit item=%s: %v", item.ID, commitErr)
	}

	// Push branch to origin.
	if pushErr := g.PushBranch(); pushErr != nil {
		l.stayInReviewAndNotify(ctx, item.ID, item.Title, "push failed", pushErr)
		return
	}

	// Create (or locate existing) PR.
	var prURL string
	var prNumber int
	reuse, reuseErr := l.canReuseTrackedPR(ctx, item, wt)
	if reuseErr != nil {
		l.stayInReviewAndNotify(ctx, item.ID, item.Title, "could not verify the tracked PR", reuseErr)
		return
	}
	if reuse {
		// PR already exists from a previous attempt — just use it.
		prURL = item.PrURL
		prNumber = item.PrNumber
		log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s reusing existing PR #%d", item.ID, prNumber)
	} else {
		// Pre-flight (BUG-063): a branch with zero commits ahead of main has
		// genuinely nothing to ship — CreatePR below would fail with gh's "No
		// commits between X and Y" error, which is not a retryable push/PR
		// failure. A PASS verdict already confirmed the work (it's often
		// already shipped by an earlier, unrelated PR), so route this case
		// through fallbackToDone exactly like the "no worktree at all" case
		// above, rather than leaving the item stuck in review forever behind
		// an unresolvable push_failed row. Any error from the check itself is
		// treated as inconclusive (HasCommitsAheadOfMain returns true), so a
		// broken check never blocks a real PR creation attempt.
		defaultBranch := git.ResolveDefaultBranchName(wt.RepoPath)
		if hasCommits, aheadErr := g.HasCommitsAheadOfMain(defaultBranch); aheadErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR HasCommitsAheadOfMain item=%s: %v; proceeding with PR creation attempt", item.ID, aheadErr)
		} else if !hasCommits {
			fallbackToDone(fmt.Sprintf("branch %s has no commits ahead of %s — nothing to ship", wt.BranchName, defaultBranch))
			return
		}

		origin := l.getPRFooterOrigin()
		prTitle := item.Title
		// Best-effort: without a remote URL no closing keyword is emitted.
		prRemoteURL, _ := git.RemoteURL(wt.RepoPath, "origin")
		prBody := buildFallbackPRBody(item, origin, prRemoteURL)
		if pool := l.getHeadlessCaller(); pool != nil {
			diff, _, diffErr := pipeline.GetGitDiff(ctx, wt.WorktreePath, wt.BaseCommitSHA)
			if diffErr != nil {
				log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR GetGitDiff for description item=%s: %v; using fallback body", item.ID, diffErr)
			} else {
				drafted, draftErr := headless.DraftPRDescription(ctx, pool, item.Title, item.Description, diff, wt.BranchName, func(usd float64, priced bool) {
					if usd <= 0 && priced {
						return
					}
					if costErr := l.storage.UpdateItemSessionCost(ctx, is.ID, usd, priced); costErr != nil {
						log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR failed to persist PR-description cost item=%s: %v", item.ID, costErr)
					}
				})
				if draftErr != nil {
					log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR DraftPRDescription item=%s: %v; using fallback body", item.ID, draftErr)
				} else if drafted != "" {
					prBody = appendBacklogFooter(drafted, origin, item, prRemoteURL)
				}
			}
		}
		var prErr error
		prURL, prNumber, prErr = g.CreatePR(git.PRCreateOptions{Title: prTitle, Body: prBody})
		if prErr != nil {
			l.stayInReviewAndNotify(ctx, item.ID, item.Title, "PR creation failed", prErr)
			return
		}
		// Cache PR URL + number on the item so the reconciler and UI can use
		// them. This persist is load-bearing, not best-effort (BUG-040): every
		// downstream reconciler (ReconcilePRPending's FindPRPendingItems query,
		// EnablePRAutoMerge below) requires a real PrNumber/PrURL on the STORED
		// item, not just the local prURL/prNumber variables here. Previously a
		// failure here was only logged, and pushAndCreatePR proceeded
		// unconditionally to resolveToPRPending below — landing the item in
		// pr_pending with pr_number=0/pr_url="", permanently invisible to
		// FindPRPendingItems' PrNumberGT(0) filter and everything downstream of
		// it, with nothing left to retry. Treat a persist failure exactly like
		// a push/PR-creation failure: stay in review so a human (or the next
		// TriggerReReview) can retry, rather than silently entering that dead
		// end.
		// The item-direct link and state row go in the same transaction as the fields
		// (BUG-058 narrowed), so the refresher polls the PR and the gate sees it.
		if updateErr := l.storage.SetItemPRFieldsWithLink(ctx, item.ID, prURL, prNumber, domain.AttachSourcePRCreationService); updateErr != nil {
			l.stayInReviewAndNotify(ctx, item.ID, item.Title, fmt.Sprintf("failed to persist new PR #%d fields", prNumber), updateErr)
			return
		}
	}

	// Enable GitHub auto-merge so the PR merges automatically once CI passes.
	// Best-effort: repos without branch protection or auto-merge enabled will fail here.
	// ReconcilePRPending still polls and will detect the merge if one happens some other
	// way, but nothing will ever *initiate* the merge for this PR without auto-merge — the
	// operator must merge it manually, so this needs a notification, not just a log line
	// (same silent-failure pattern found and fixed elsewhere in this codebase — see
	// docs/tasks/backlog-feature-improvement.md).
	l.armAutoMerge(ctx, g, item, wt.RepoPath, prURL, prNumber)

	// Request a GitHub Copilot review so async Copilot feedback has a chance
	// to land before the item goes unwatched at pr_pending. Best-effort: a
	// missing Copilot review is a missed nicety, not a missed auto-merge path
	// (lower notification priority than the auto-merge failure above).
	if reviewErr := g.RequestCopilotReview(ctx, prNumber); reviewErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR RequestCopilotReview item=%s pr=%d: %v", item.ID, prNumber, reviewErr)
		l.notify(item.ID,
			"Copilot review not requested",
			fmt.Sprintf("%s — PR #%d could not get a Copilot review request (%v).", item.Title, prNumber, reviewErr),
			8,            // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			false, false, // urgent, important — a missed nicety per the comment above, not a missed auto-merge path
		)
	} else {
		log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s PR #%d Copilot review requested", item.ID, prNumber)
	}

	// Transition to pr_pending.
	if transErr := l.resolveToPRPending(ctx, item.ID, "", "pushAndCreatePR"); transErr != nil {
		l.handlePRPendingTransitionFailed(ctx, item.ID, "pushAndCreatePR", transErr)
		return
	}
	log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s → pr_pending (PR #%d %s)", item.ID, prNumber, prURL)
}

// armAutoMerge sets the PR to auto-merge, unless the hold is on.
func (l *BacklogLifecycleListener) armAutoMerge(ctx context.Context, g prCreator, item *backlogdto.BacklogItemData, repoPath, prURL string, prNumber int) {
	if l.deferAutoMergeIfHeld(repoPath, prURL, prNumber) {
		log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s PR #%d auto-merge held", item.ID, prNumber)
		return
	}
	preflightSent := l.autoMergePreflight(repoPath, item.ID)
	if autoErr := g.EnablePRAutoMerge(ctx, prNumber); autoErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] pushAndCreatePR auto-merge item=%s pr=%d: %v", item.ID, prNumber, autoErr)
		// A preflight sent for this PR already covers it: one message per PR.
		if !preflightSent {
			l.notify(item.ID,
				"Auto-merge not enabled",
				fmt.Sprintf("%s — PR #%d could not be set to auto-merge (%v). It will need to be merged manually once checks pass.", item.Title, prNumber, autoErr),
				8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
				false, true, // urgent, important — needs eventual manual merge, but only once checks pass
			)
		}
	} else {
		log.InfoLog().Printf("[BacklogLifecycle] pushAndCreatePR item=%s PR #%d auto-merge enabled", item.ID, prNumber)
		l.disarmIfHeld(ctx, repoPath, prURL, prNumber)
	}
}

func prePRCommitMessage(itemTitle string) string {
	return fmt.Sprintf("[claudesquad] work complete for %q (pre-PR)", itemTitle)
}

// canReuseTrackedPR reports whether pushAndCreatePR may reuse the item's recorded PR.
// With reader:backlog on it must still be open on this item's branch (a closed or
// foreign PR is replaced by a fresh one); a lookup failure is returned so the caller
// retries instead of opening a duplicate. Scope off: any recorded PR is reused, as before.
func (l *BacklogLifecycleListener) canReuseTrackedPR(ctx context.Context, item *backlogdto.BacklogItemData, wt domain.GitWorktreeData) (bool, error) {
	if item.PrNumber <= 0 || item.PrURL == "" {
		return false, nil
	}
	if !l.backlogReaderEnabled() {
		return true, nil
	}
	info, err := l.getPRByNumberFinder()(ctx, wt.RepoPath, item.PrURL, item.PrNumber)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(info.State, "open") && info.HeadRef == wt.BranchName, nil
}

const (
	autoMergePreflightWindow = 24 * time.Hour
	autoMergePreflightType   = 10 // sessionv1.NotificationType_NOTIFICATION_TYPE_INFO
)

// autoMergePreflight warns once per repo per 24h that the repo disallows
// auto-merge. It reads the repo-settings cache only: a cold cache starts a
// background warm-up and sends nothing, so PR creation never waits on GitHub.
// Reports whether a notification was sent.
func (l *BacklogLifecycleListener) autoMergePreflight(repoPath, itemID string) bool {
	l.repoSettingsMu.Lock()
	seam := l.repoSettings
	l.repoSettingsMu.Unlock()
	if seam.Cached == nil || seam.Fetch == nil {
		return false
	}
	ref, err := github.GetOwnerRepoFromRemote(repoPath, repopath.EnterpriseHostsForRemoteParsing())
	if err != nil || !ref.IsValid() {
		return false
	}
	res, ok := seam.Cached(ref)
	if !ok {
		l.warmRepoSettings(seam, ref)
		return false
	}
	if allowed, known := res.AutoMerge(); !known || allowed {
		return false
	}
	key := fmt.Sprintf("automerge-off:%s/%s", domain.NormalizeHost(ref.Host()), ref)
	if !l.claimPreflight(key) {
		return false
	}
	l.notify(itemID,
		"Auto-merge unavailable",
		fmt.Sprintf("Repo %s does not allow auto-merge. PR will still be created.", ref),
		autoMergePreflightType,
		false, false,
	)
	return true
}

// claimPreflight records key as sent unless it was sent within the window.
func (l *BacklogLifecycleListener) claimPreflight(key string) bool {
	l.repoSettingsMu.Lock()
	defer l.repoSettingsMu.Unlock()
	now := time.Now
	if l.preflightNowFn != nil {
		now = l.preflightNowFn
	}
	t := now()
	if last, seen := l.preflightSentAt[key]; seen && t.Sub(last) < autoMergePreflightWindow {
		return false
	}
	if l.preflightSentAt == nil {
		l.preflightSentAt = map[string]time.Time{}
	}
	l.preflightSentAt[key] = t
	return true
}

// warmRepoSettings fetches settings in the background (singleflight and the
// 2s timeout live in the github cache) so a later PR can warn. A failed fetch
// sends nothing.
func (l *BacklogLifecycleListener) warmRepoSettings(seam RepoSettingsSeam, ref github.RepoRef) {
	key := ref.String() + "@" + ref.Host()
	l.repoSettingsMu.Lock()
	if l.preflightInflight[key] {
		l.repoSettingsMu.Unlock()
		return
	}
	if l.preflightInflight == nil {
		l.preflightInflight = map[string]bool{}
	}
	l.preflightInflight[key] = true
	l.preflightWarmWG.Add(1)
	l.repoSettingsMu.Unlock()
	go func() {
		defer l.preflightWarmWG.Done()
		defer func() {
			l.repoSettingsMu.Lock()
			delete(l.preflightInflight, key)
			l.repoSettingsMu.Unlock()
		}()
		ctx := github.WithGitHubCallOrigin(l.shutdownCtx, github.OriginBacklogSync)
		seam.Fetch(ctx, ref)
	}()
}

// Openings of push_failed context phrases that later steps match on.
const (
	prPendingTransitionFailed = "pr_pending transition failed"
	doneTransitionFailed      = "done transition failed"
)

// reportFailedDoneFallback records a failed done write for work with nothing to
// ship. In review, the push_failed row stops the unprocessed-verdict sweep from
// shipping again and its backoff retries; the row cannot exist in other statuses.
func (l *BacklogLifecycleListener) reportFailedDoneFallback(ctx context.Context, item *backlogdto.BacklogItemData, reason string, transErr error) {
	detail := reason + ", but the " + doneTransitionFailed
	if item.Status != string(domain.BacklogStatusReview) {
		l.notifyTransitionFailed(item.ID, item.Title, detail, transErr)
		return
	}
	l.stayInReviewTitled(ctx, "Status update failed after work completed", item.ID, item.Title, detail, transErr)
}

// stayInReviewAndNotify handles push/PR-creation failures for both
// pushAndCreatePR and shipViaAgentOrFallback (BUG-063). Unlike fallbackToDone,
// this must NOT transition the item: pushAndCreatePR's callers may have
// committed code to the worktree that never reached GitHub, and
// shipViaAgentOrFallback's caller cannot tell whether the agent-driven
// one-shot actually created a real PR it just failed to parse/persist a
// reference to — in both cases marking the item done or pr_pending would
// risk silently discarding real work or duplicating a PR. The item stays in
// review — a human can retry via TriggerReReview, or fix the underlying
// issue (auth, network, branch protection, a storage error) and let the next
// review pass retry.
func (l *BacklogLifecycleListener) stayInReviewAndNotify(ctx context.Context, itemID, itemTitle, reason string, err error) {
	l.stayInReviewTitled(ctx, "PR creation failed", itemID, itemTitle, reason, err)
}

// stayInReviewTitled is stayInReviewAndNotify for a failure that is not PR creation.
func (l *BacklogLifecycleListener) stayInReviewTitled(ctx context.Context, toastTitle, itemID, itemTitle, reason string, err error) {
	log.WarningLog().Printf("[BacklogLifecycle] item=%s: %s: %v — leaving in review", itemID, reason, err)

	notifyToast := func() {
		l.notify(itemID,
			toastTitle,
			fmt.Sprintf("%s — %s: %v. Retry or investigate manually.", itemTitle, reason, err),
			7,          // sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR
			true, true, // urgent, important
		)
	}

	// Durable push_failed row (Story 2.1.6). Also doubles as the ephemeral
	// toast's dedup key below.
	er := l.storage.Repo
	applied, markErr := er.MarkStuck(ctx, itemID, domain.StuckReasonPushFailed, domain.BacklogStatusReview,
		fmt.Sprintf("%s: %v", reason, err))
	if markErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] MarkStuck(push_failed) item=%s: %v", itemID, markErr)
		return
	}
	if !applied {
		return
	}

	// Notify-once dedup (same pattern as markAbandonedReview and the other
	// stuck reasons): MarkStuckNotified only flips notified_at nil -> now
	// once per open stuck-state row, so repeated calls for the same
	// still-open failure (e.g. a non-fast-forward push retried every
	// reconciliation tick) skip the ephemeral ERROR toast after the first —
	// this is what was previously firing a fresh "PR creation failed" toast
	// every few seconds with no dedup. The toast fires again only once the
	// row is resolved (push/PR succeeds) and later reopens on a new failure.
	notifiedNow, notifyErr := er.MarkStuckNotified(ctx, itemID, domain.StuckReasonPushFailed)
	if notifyErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] MarkStuckNotified(push_failed) item=%s: %v", itemID, notifyErr)
		return
	}
	if !notifiedNow {
		return
	}
	notifyToast()
}

// resolveToPRPending performs the transition+resolve tail shared by every
// path that moves a backlog item from review to pr_pending because a PR now
// exists: the status transition itself, then — on success — resolving any
// open push_failed/abandoned_review rows immediately rather than waiting for
// the self-heal sweep's next tick (Task 2.1.5a). note is attached to the
// transition's audit event; caller identifies the log prefix used by the
// (always best-effort) stuck-resolution calls. Returns the transition error,
// if any, so callers can apply their own logging/fallback behavior.
func (l *BacklogLifecycleListener) resolveToPRPending(ctx context.Context, itemID, note, caller string) error {
	precondition := &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusReview), Note: note}
	if _, transErr := l.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerResolveToPRPending, ItemID: itemID, To: domain.BacklogStatusPRPending, Precondition: precondition, TriggeredBy: instance.TriggeredBySystem,
	}); transErr != nil {
		return transErr
	}
	l.resolveStuckLogged(ctx, l.storage.Repo, itemID, domain.StuckReasonPushFailed, caller)
	l.resolveStuckLogged(ctx, l.storage.Repo, itemID, domain.StuckReasonAbandonedReview, caller)
	return nil
}

// recoverDriftedPRItem attempts to recover a single item whose real, cached
// PR reference (prNumber/prUrl) has drifted out of ReconcilePRPending's view
// — see FindDriftedPRItems' doc comment for the drift mechanism. Recovery is
// a single CAS transition back to pr_pending, scoped to the item's own
// currently-observed status/updated_at so a genuine concurrent transition
// (e.g. a fresh work/review session starting between the caller's read and
// this write) simply loses the CAS and is left alone rather than clobbered —
// the same "anchor on reality, never force" discipline BUG-026's fix
// established for TransitionBacklogItemStatus itself. Callers must have
// already confirmed no active work/review session exists for this item
// (hasActiveSession) before calling — this function does not re-check.
// Returns true if the item was recovered. Best-effort: errors are logged,
// never returned.
func (l *BacklogLifecycleListener) recoverDriftedPRItem(ctx context.Context, item *backlogdto.BacklogItemData, caller string) bool {
	updatedAt := item.UpdatedAt
	precondition := &backlogdto.BacklogItemPrecondition{
		ExpectedStatus:    item.Status,
		ExpectedUpdatedAt: &updatedAt,
		Note: fmt.Sprintf("self-heal (%s): recovered from drift — item has PR #%d (%s) cached but status was %q, not pr_pending",
			caller, item.PrNumber, item.PrURL, item.Status),
	}
	if _, transErr := l.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerRecoverDriftedPR, ItemID: item.ID, To: domain.BacklogStatusPRPending, Precondition: precondition, TriggeredBy: instance.TriggeredBySystem,
	}); transErr != nil {
		if domain.IsGateDenial(transErr) {
			log.Debug("[BacklogLifecycle] recoverDriftedPRItem: transition denied, will retry next tick", "caller", caller, "item", item.ID, "error", transErr)
			return false
		}
		log.WarningLog().Printf("[BacklogLifecycle] recoverDriftedPRItem(%s) item=%s: recovery transition failed (likely a concurrent legitimate transition, will retry next tick): %v", caller, item.ID, transErr)
		return false
	}
	log.WarningLog().Printf("[BacklogLifecycle] recoverDriftedPRItem(%s) item=%s: recovered from status drift — PR #%d (%s) was stranded at status %q with no active session; transitioned back to pr_pending", caller, item.ID, item.PrNumber, item.PrURL, item.Status)
	l.resolveUntrackedPRHold(ctx, item.ID, caller)
	l.notify(item.ID,
		"Backlog item recovered from stuck state",
		fmt.Sprintf("%s — had an open PR (#%d) but its status had drifted away from tracking; automatically recovered and resumed polling.", item.Title, item.PrNumber),
		10,           // sessionv1.NotificationType_NOTIFICATION_TYPE_INFO
		false, false, // urgent, important — good-news/informational, already resolved
	)
	return true
}

// handlePRPendingTransitionFailed is called when resolveToPRPending fails
// after prNumber/prUrl were already durably persisted on the item — the
// exact drift mechanism FindDriftedPRItems' doc comment describes (a
// concurrent legitimate event, e.g. markAbandonedReview's grace period
// respawning a review pass while an agent-driven ship is still mid-flight,
// wins the race and moves status away from "review" before this call's own
// CAS-gated transition to pr_pending lands). Rather than silently leaving
// the item stranded until the periodic reconcileDriftedPRItems sweep's next
// tick (ReconcileStuck runs every 60s — server/dependencies.go), this
// attempts the same recovery immediately: if nothing is actively working the
// item right now, transition it straight back to pr_pending so it re-enters
// ReconcilePRPending's view in this same tick. If something IS actively
// working it (a legitimate concurrent event genuinely owns the item now),
// recovery correctly declines — the periodic sweep remains the backstop for
// whenever that session later ends without itself resolving to pr_pending.
// Also correctly no-ops when the "failure" was actually a harmless race with
// another writer that already landed the same transition (e.g.
// RecordPRCreatedOutOfBand beating shipViaAgentOrFallback to it) — the
// re-fetched item's status is checked before attempting anything. An item still
// in review afterwards gets a push_failed row, so retries follow its backoff.
func (l *BacklogLifecycleListener) handlePRPendingTransitionFailed(ctx context.Context, itemID, caller string, transErr error) {
	log.WarningLog().Printf("[BacklogLifecycle] %s pr_pending transition item=%s failed after PR fields were already persisted — item may be stranded with a real PR outside pr_pending tracking until self-heal recovers it: %v", caller, itemID, transErr)
	defer l.holdIfStillInReview(ctx, itemID, transErr)

	sessions, sessErr := l.storage.ListItemSessions(ctx, itemID)
	if sessErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] %s handlePRPendingTransitionFailed ListItemSessions item=%s: %v", caller, itemID, sessErr)
		return
	}
	if hasActiveSession(sessions) {
		log.InfoLog().Printf("[BacklogLifecycle] %s handlePRPendingTransitionFailed item=%s: active session found, leaving recovery to the next reconcileDriftedPRItems tick", caller, itemID)
		return
	}
	item, getErr := l.storage.GetBacklogItem(ctx, itemID)
	if getErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] %s handlePRPendingTransitionFailed GetBacklogItem item=%s: %v", caller, itemID, getErr)
		return
	}
	if item.PrNumber <= 0 || item.PrURL == "" ||
		item.Status == string(domain.BacklogStatusPRPending) || terminalstate.IsTerminalStatus(domain.BacklogStatus(item.Status)) {
		return // already recovered, or resolved to a terminal state, by the time we got here
	}
	l.recoverDriftedPRItem(ctx, item, caller)
}

// holdIfStillInReview records a failed pr_pending transition on an item that
// nothing moved out of review.
func (l *BacklogLifecycleListener) holdIfStillInReview(ctx context.Context, itemID string, transErr error) {
	item, err := l.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] holdIfStillInReview GetBacklogItem item=%s: %v", itemID, err)
		return
	}
	if item.Status == string(domain.BacklogStatusReview) {
		l.stayInReviewTitled(ctx, "PR not tracked yet", itemID, item.Title, prPendingTransitionFailed, transErr)
	}
}

// resolveUntrackedPRHold clears a push_failed row recorded for the pr_pending
// write that has now happened. Any other failure stays: the PR may lack that work.
func (l *BacklogLifecycleListener) resolveUntrackedPRHold(ctx context.Context, itemID, caller string) {
	rows, err := l.storage.ListStuckStatesForItem(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] %s resolveUntrackedPRHold item=%s: %v", caller, itemID, err)
		return
	}
	if slices.ContainsFunc(rows, func(row backlogdto.StuckStateHistoryData) bool {
		return row.Reason == domain.StuckReasonPushFailed && strings.HasPrefix(row.Context, prPendingTransitionFailed)
	}) {
		l.resolveStuckLogged(ctx, l.storage.Repo, itemID, domain.StuckReasonPushFailed, caller)
	}
}

// reconcileDriftedPRItems is the periodic self-heal detector for the drift
// class FindDriftedPRItems queries: items with a real, cached PR reference
// whose status has fallen out of ReconcilePRPending's view with nothing left
// actively working on them. Registered immediately before ReconcilePRPending
// (Task: PR-lifecycle drift self-heal) so a recovered item is picked up by
// the merge/CI polling sweep in the very same tick rather than waiting an
// extra cycle. Best-effort: query failures are logged, never returned.
func (l *BacklogLifecycleListener) reconcileDriftedPRItems(ctx context.Context, er *session.EntRepository) {
	items, err := er.FindDriftedPRItems(ctx)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileDriftedPRItems query error: %v", err)
		return
	}
	for _, item := range items {
		itemData := backlogstore.BacklogItemToData(item)
		l.recoverDriftedPRItem(ctx, &itemData, "reconcileDriftedPRItems")
	}
}

// reconcilePushFailedItems retries the push+PR flow for every open
// push_failed stuck row still anchored at "review" — see the doc comment on
// its ReconcileStuck call site for why this periodic sweep is needed at all
// (pushAndCreatePR itself only ever runs in response to a review-session
// event, so an item with no active session would otherwise never get a
// second attempt). While the item remains at "review", resolution happens
// through resolveToPRPending once a retried push succeeds — selfHealStuck's
// terminal-anchor case only backstops the item reaching done/archived some
// other way (see its doc comment), so this loop's own row-status filter
// below still only needs to consider "review" as an active retry target.
// Best-effort: query failures are logged, never returned.
func (l *BacklogLifecycleListener) reconcilePushFailedItems(ctx context.Context, er *session.EntRepository) {
	open, err := er.FindOpenStuckStates(ctx)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcilePushFailedItems FindOpenStuckStates error: %v", err)
		return
	}
	for _, row := range open {
		if row.Reason != domain.StuckReasonPushFailed {
			continue
		}
		if row.ItemStatus != domain.BacklogStatusReview {
			continue // no longer applicable to this item's current state
		}
		// A retried push ends in the same denied review->pr_pending/done write, and
		// would spend a backoff attempt and a git push per tick doing it.
		if l.heldByTransitionDenial(ctx, &backlogdto.BacklogItemData{ID: row.ItemID, Status: string(row.ItemStatus)}, "push_failed") {
			continue
		}
		l.retryPushFailedWithBackoffGate(ctx, row.ItemID, row.ItemTitle, row.Context)
	}
}

// unrecoverableByMergeSignatures are substrings (case-insensitive) of a
// push_failed row's stored Context (set by stayInReviewAndNotify as
// "<reason>: <err>") that indicate the original failure was NOT a
// non-fast-forward rejection and therefore cannot be fixed by
// attemptPushRemediation's fetch+merge+retry — the only remediation it knows
// how to do (see its doc comment: it reconciles the exact "something else
// advanced origin's copy of this branch" shape). Auth/permission/protection
// failures need a human (rotate a token, request access, adjust branch
// protection); retrying the identical push after a no-op merge only wastes a
// remediation attempt and repeats a notification that already told the
// operator nothing new. Deliberately a narrow, conservative list: an
// unmatched (unknown or genuinely FF-shaped) error still falls through to
// the existing merge+retry path unchanged — see
// isNonFastForwardRecoverable's doc comment for why false positives here
// (skipping a retry that might have worked) are worse than the reverse.
// Deliberately no bare "403"/"401": failureContext embeds the raw
// error text, which routinely contains commit SHAs, refs, or URLs — a hex
// SHA has a real chance of containing that digit sequence by coincidence,
// which would misclassify a genuinely recoverable non-fast-forward failure
// as unrecoverable. Each signature below instead requires enough
// surrounding context (a status-code phrase, or prose specific to
// auth/permission/branch-protection) that a coincidental substring match in
// unrelated hex/URL text is implausible. Likewise no bare "not permitted"
// (matches unrelated OS/filesystem errors like sandboxed "operation not
// permitted") — "you don't have push access"/"you are not permitted to
// push" below cover the git-specific phrasing without that breadth.
var unrecoverableByMergeSignatures = []string{
	"permission denied",
	"authentication failed",
	"could not read username",
	"could not read password",
	"403 forbidden",
	"http 403",
	"401 unauthorized",
	"http 401",
	"bad credentials",
	"protected branch",
	"required status check",
	"required review",
	"you don't have push access",
	"you are not permitted to push",
	"signed commits",
	// Another repo's PR that will not pick up the branch, or that agent output
	// named and could not be tied to the item: merging and pushing again helps neither.
	"open a follow-up pr",
	outputPRRejected,
	outputPRUnchecked,
}

// isNonFastForwardRecoverable reports whether failureContext (a push_failed
// row's stored Context) looks like something attemptPushRemediation's
// fetch+merge+retry can plausibly fix, as opposed to a cause
// unrecoverableByMergeSignatures already knows a merge cannot touch.
// Defaults to true (assume recoverable, attempt the retry) for an empty or
// unrecognized context — this stays fail-open on purpose, matching
// retryPushFailedWithBackoffGate's own RemediationDue fail-open rationale:
// skipping a retry that might have worked (a false "unrecoverable") is worse
// than running one more harmless no-op merge+push against a cause this
// classifier doesn't recognize.
func isNonFastForwardRecoverable(failureContext string) bool {
	lower := strings.ToLower(failureContext)
	for _, sig := range unrecoverableByMergeSignatures {
		if strings.Contains(lower, sig) {
			return false
		}
	}
	return true
}

// retryPushFailedWithBackoffGate dispatches attemptPushRemediation through
// the shared remediation backoff gate (Storage.RemediationDue,
// session/backlog_remediation.go) — the "push_failed" reason's remediation
// action per docs/tasks/backlog-stuck-item-auto-remediation.md Phase B.
// Mirrors autoReopenWithBackoffGate's shape (bare goroutine, no semaphore —
// a git fetch+merge+push is seconds, not the minutes a headless LLM respawn
// can take, so the reviewSem markAbandonedReview/ReconcileStuck's
// review-gate respawns share is not needed here). Best-effort: gate
// query/write errors are logged, never returned, and fail OPEN (still
// attempts the retry) rather than silently stranding the item — same
// rationale as autoReopenWithBackoffGate. failureContext is the stuck row's
// stored Context, threaded through to attemptPushRemediation so it can tell
// a recoverable non-fast-forward rejection apart from a cause a merge cannot
// fix (see isNonFastForwardRecoverable) — RemediationDue's own backoff/park
// bookkeeping is unaffected either way, so an item still eventually parks
// via MaxRemediationAttempts even when every attempt below is skipped as
// unrecoverable.
func (l *BacklogLifecycleListener) retryPushFailedWithBackoffGate(ctx context.Context, itemID, itemTitle, failureContext string) {
	due, justParked, gateErr := l.storage.RemediationDue(ctx, itemID, domain.StuckReasonPushFailed)
	if gateErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] retryPushFailedWithBackoffGate RemediationDue item=%s: %v", itemID, gateErr)
		due = true // fail open — see autoReopenWithBackoffGate's identical rationale
	}
	if justParked {
		l.notify(itemID,
			"Auto-rework paused",
			fmt.Sprintf("%s — automated push retry has been attempted %d times over an extended period without resolving. It now needs manual attention; use Reset to retry the push, or Re-review to ship from a fresh verdict.", itemTitle, session.MaxRemediationAttempts),
			8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			true, true, // urgent, important — automated retry gave up; a genuine dead end
		)
	}
	if !due {
		log.InfoLog().Printf("[BacklogLifecycle] retryPushFailedWithBackoffGate item=%s: push_failed remediation backoff not yet due, skipping retry", itemID)
		return
	}

	go func() {
		l.attemptPushRemediation(l.shutdownCtx, itemID, itemTitle, failureContext)
	}()
}

// attemptPushRemediation is the push_failed remediation action dispatched by
// retryPushFailedWithBackoffGate once RemediationDue grants an attempt. It
// fetches the branch's current remote ref and merges it into the worktree
// (via the injected branchReconciler — git.MergeMainIntoWorktree in
// production, despite the "main" name it fetches+merges whatever branch
// name is passed; here that's the item's OWN branch, which reconciles the
// exact non-fast-forward-rejection shape live-repro'd on 2026-07-20:
// c2ad7bf3-91bf-4d47-8654-0f2f20869080's stelekit branch was rejected
// because something else advanced origin's copy of the same branch name).
// On a clean merge (or if the branch was already up to date — e.g. a
// previous remediation attempt already fixed it but the push itself failed
// for an unrelated transient reason), retries the full push+PR flow via
// pushAndCreatePR, which resolves the push_failed row on success through its
// existing resolveToPRPending call. A real content conflict is NOT
// auto-resolved — per the task scope, merge conflicts need a human; the
// item is left stuck (still governed by the normal backoff schedule, so it
// eventually parks after MaxRemediationAttempts) with a notification naming
// the conflicting files.
//
// failureContext (the push_failed row's stored Context) is checked via
// isNonFastForwardRecoverable BEFORE any of the above runs: when it matches
// a known unrecoverable-by-merge signature (auth/permission/branch
// protection — see unrecoverableByMergeSignatures), this skips the
// merge+retry entirely and surfaces a distinct notification explaining why,
// rather than blindly rerunning the identical failing push every backoff
// tick with no new information for the operator.
func (l *BacklogLifecycleListener) attemptPushRemediation(ctx context.Context, itemID, itemTitle, failureContext string) {
	if !isNonFastForwardRecoverable(failureContext) {
		log.InfoLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: recorded failure (%q) doesn't look like a non-fast-forward rejection; skipping merge+retry", itemID, failureContext)
		l.notify(itemID,
			"Automated push retry skipped",
			fmt.Sprintf("%s — the recorded push failure (%s) is not something a fetch+merge retry can fix. Fix the cause, then use Re-review to ship again; if a PR already exists, call report_pr_created from the item's work session.", itemTitle, failureContext),
			7,          // sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR
			true, true, // urgent, important — a genuine dead end needing manual investigation
		)
		return
	}

	item, err := l.storage.GetBacklogItem(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation GetBacklogItem item=%s: %v", itemID, err)
		return
	}
	if item.Status != string(domain.BacklogStatusReview) {
		log.DebugLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: status is now %s, not review — skipping", itemID, item.Status)
		return
	}

	sessions, err := l.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation ListItemSessions item=%s: %v", itemID, err)
		return
	}
	var lastWork *backlogdto.ItemSessionSummary
	for i := range sessions {
		// Ascending by CreatedAt (ListItemSessions' query order) — keep
		// overwriting so this ends up holding the *most recent* work
		// session, mirroring the identical pattern in ReconcilePRPending's
		// ship-snapshot path.
		if sessions[i].Role == instance.SessionRoleWork {
			s := sessions[i]
			lastWork = &s
		}
	}
	if lastWork == nil {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: no work session found, cannot retry push", itemID)
		return
	}

	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWork.SessionUUID)
	if wtErr == nil && wt.WorktreePath == "" && strings.Contains(failureContext, doneTransitionFailed) {
		l.pushAndCreatePR(ctx, item, *lastWork) // nothing to push: this retries the done write
		return
	}
	if wtErr != nil || wt.WorktreePath == "" {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: no worktree available (%v), cannot retry push", itemID, wtErr)
		return
	}

	result, mergeErr := l.getBranchReconciler()(wt.WorktreePath, wt.BranchName)
	if mergeErr != nil && strings.Contains(mergeErr.Error(), "couldn't find remote ref") {
		// The first push never reached origin: nothing to merge, just push.
		result, mergeErr = &git.MergeMainResult{}, nil
	}
	if mergeErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: fetch/merge of origin/%s failed: %v — will retry on next backoff window", itemID, wt.BranchName, mergeErr)
		return
	}
	if result.Conflicted {
		log.WarningLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: origin/%s conflicts with the local worktree in %v — cannot auto-resolve", itemID, wt.BranchName, result.ConflictedFiles)
		l.notify(itemID,
			"Manual rebase needed",
			fmt.Sprintf("%s — the remote branch has diverged in a way that conflicts with this item's committed work (%s). Automated retry cannot resolve real content conflicts; resolve manually and push, or use Reset to try again automatically after fixing it.", itemTitle, strings.Join(result.ConflictedFiles, ", ")),
			7,          // sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR
			true, true, // urgent, important — a real content conflict needs a human
		)
		return
	}

	log.InfoLog().Printf("[BacklogLifecycle] attemptPushRemediation item=%s: origin/%s reconciled (upToDate=%v merged=%v), retrying push", itemID, wt.BranchName, result.UpToDate, result.Merged)
	l.pushAndCreatePR(ctx, item, *lastWork)
}

// RecordPRCreatedOutOfBand records a PR that was created for workSessionUUID
// through a path other than pushAndCreatePR and transitions the linked
// backlog item straight to pr_pending via the shared resolveToPRPending tail.
// (Named "Record", not "Notify", to avoid confusion with l.notify — the
// user-facing toast helper used elsewhere in this file; this method mutates
// backlog-item state, it doesn't just surface a message.)
//
// Why this exists: pushAndCreatePR is the *only* place that ever writes
// pr_pending, but it is reached exclusively via the automated
// handleReviewSessionExited(PASS) → pushAndCreatePR call chain. The Review
// Queue's manual "Create PR" button (web-app/src/components/sessions/
// ReviewQueuePanel.tsx) drives a completely separate path —
// SessionService.RunOneShot (server/services/session_service.go) — that runs
// an ad hoc `claude -p <prompt>` in the worktree and only ever persists the
// resulting PR URL onto the *session* record (inst.SetGitHubPR). It has no
// knowledge of backlog items at all, so a backlog-linked item whose PR was
// created this way never left "review" — ReconcilePRPending's FindPRPendingItems
// query structurally cannot find it, since it only looks at items already in
// pr_pending. Left in "review", the item instead accumulates
// in_progress↔review bounce churn from unrelated reconciliation and eventually
// reports stuck-reason BOUNCING instead of the correct pr_ready_unmerged. This
// is the root cause traced in docs/tasks/backlog-feature-improvement.md's
// "second, compounding root cause" note for PR #157.
//
// No-op if the listener is disabled, the caller has no PR info, the session
// isn't backlog-linked, or the item isn't currently "review" (avoids
// clobbering any other in-flight transition). That guard narrows, but does
// not eliminate, a race with a concurrent pushAndCreatePR call on the same
// item: TransitionBacklogItemStatus's precondition check is a read-then-write
// (Get, check in memory, then Save) rather than a true atomic compare-and-
// swap, so both calls can observe "review" and both succeed. That's harmless
// here — both write the same target status and equivalent PR fields — but it
// means two BacklogStatusEvent audit rows can be written instead of one, not
// that exactly one call is guaranteed to win.
//
// Known limitation (not fixed here — see PR description): unlike
// pushAndCreatePR, this does not attempt EnablePRAutoMerge, since it has no
// worktree/git handle to call it with; a PR created via this path currently
// requires a manual merge. prURL must pass acceptsItemOutputPR; a PR in the
// workspace repo is not otherwise checked against GitHub here.
func (l *BacklogLifecycleListener) RecordPRCreatedOutOfBand(ctx context.Context, workSessionUUID, prURL string, prNumber int) {
	if !l.enabled.Load() || prURL == "" || prNumber <= 0 {
		return
	}
	is, err := l.storage.GetItemSessionBySessionUUID(ctx, workSessionUUID)
	if err != nil {
		// Not backlog-linked (or lookup failed) — nothing to reconcile. Debug,
		// not Error: the overwhelming majority of RunOneShot callers are
		// non-backlog sessions, so this is the expected common case.
		log.DebugLog().Printf("[BacklogLifecycle] RecordPRCreatedOutOfBand GetItemSessionBySessionUUID(%s): %v", workSessionUUID, err)
		return
	}
	item, err := l.storage.GetBacklogItem(ctx, is.BacklogItemID)
	if err != nil {
		log.ErrorLog().Printf("[BacklogLifecycle] RecordPRCreatedOutOfBand GetBacklogItem session=%s item=%s: %v", workSessionUUID, is.BacklogItemID, err)
		return
	}
	if item.Status != string(domain.BacklogStatusReview) {
		// Only review→pr_pending is a valid transition here. If the item is
		// already pr_pending (e.g. pushAndCreatePR beat us to it) or anywhere
		// else, leave it alone rather than fighting the item's real owner.
		return
	}
	if accepted, checkErr := l.acceptsItemOutputPR(ctx, item, prURL, prNumber); !accepted {
		if ctx.Value(shipReportsRejection{}) != nil {
			return
		}
		rejection := outputPRRejection(checkErr)
		log.WarningLog().Printf("[BacklogLifecycle] RecordPRCreatedOutOfBand item=%s %q: %v", item.ID, prURL, rejection)
		l.notify(item.ID,
			"PR not recorded",
			fmt.Sprintf("%s — %s was not recorded on this item: %v.", item.Title, prURL, rejection),
			8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			false, true, // urgent, important
		)
		return
	}

	if updateErr := l.storage.SetItemPRFieldsWithLink(ctx, item.ID, prURL, prNumber, domain.AttachSourcePRCreationService); updateErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] RecordPRCreatedOutOfBand store PR fields item=%s: %v", item.ID, updateErr)
	}

	note := "PR created via manual Review Queue Create-PR flow (RunOneShot), not the automated pushAndCreatePR path"
	if transErr := l.resolveToPRPending(ctx, item.ID, note, "RecordPRCreatedOutOfBand"); transErr != nil {
		l.handlePRPendingTransitionFailed(ctx, item.ID, "RecordPRCreatedOutOfBand", transErr)
		return
	}
	log.InfoLog().Printf("[BacklogLifecycle] RecordPRCreatedOutOfBand item=%s session=%s → pr_pending (PR #%d %s, via manual RunOneShot flow)", item.ID, workSessionUUID, prNumber, prURL)
}

// CaptureShipSnapshot durably captures the GitHub PR/review/CI state and the
// per-file diff stats for item at the moment its PR merges, so that data
// survives worktree cleanup once the item reaches "done" — the core
// unified-vcs-widget requirement. It is a free function, not a method on
// BacklogLifecycleListener: it needs no state from that type beyond
// *Storage, which is passed explicitly here (per
// the `interface-pollution-checklist` skill, a method only earns its
// receiver when it genuinely needs the type's other state).
//
// Two data groups are captured independently — a failure in one must never
// discard a success in the other:
//   - Group A (GitHub): mapped from the already-fetched prStatus.
//     CaptureShipSnapshot makes no GitHub call of its own. prStatus == nil
//     means group A already failed before this function was even called
//     (e.g. the caller's own GetPRStatus errored) — that's a valid input,
//     not a bug. PRStatus does not expose a raw CI-conclusion string
//     (worktree_git.go:330-345's field list), so ShippedCheckConclusion is
//     derived from CIFailing as "failure"/"success" — a minor, accepted
//     fidelity gap versus Session.githubCheckConclusion.
//   - Group B (file stats): computed independently via
//     git.FileStatsBetween(item.RepoPath, wt.BaseCommitSHA, lastWork.LastCommitSha),
//     JSON-encoded into ShippedFileStats.
//
// Whichever group(s) succeed are written via one storage.UpdateBacklogItem
// call. ShippedSnapshotCaptureFailed is set true whenever either group
// failed; ShippedSnapshotAt is set whenever at least one group succeeded.
// ShippedCheckConclusion is never written as "failed" — that field holds
// only genuine CI-conclusion values; ShippedSnapshotCaptureFailed is the
// dedicated signal for a capture failure.
//
// CaptureShipSnapshot always returns nil: it never blocks the pr_pending →
// done transition, regardless of how many groups failed. Blocking done on a
// GitHub API hiccup or a pruned base SHA would leave a genuinely-merged item
// stuck in pr_pending forever, so this fails closed on data completeness,
// not on the workflow itself.
//
// No in-process cache/memoization is introduced here — every call is a
// direct write-through via UpdateBacklogItem. If a future caching layer is
// added on top of this function, it must return the locally-computed
// snapshot value rather than re-reading a cache slot after a lock is
// released, per docs/explanation/concurrency-patterns.md.
func CaptureShipSnapshot(ctx context.Context, storage *session.Storage, item *backlogdto.BacklogItemData, prStatus *git.PRStatus, lastWork *backlogdto.ItemSessionSummary, wt *domain.GitWorktreeData) error {
	var update backlogdto.BacklogItemUpdate
	groupAFailed := false
	groupBFailed := false
	anySucceeded := false

	// Group A: GitHub PR/CI/review state, from the already-fetched prStatus.
	if prStatus != nil {
		approvedCount := prStatus.ApprovedCount
		changesReqCount := prStatus.ChangesRequestedCount
		conclusion := "success"
		if prStatus.CIFailing {
			conclusion = "failure"
		}
		update.ShippedApprovedCount = &approvedCount
		update.ShippedChangesReqCount = &changesReqCount
		update.ShippedCheckConclusion = &conclusion
		anySucceeded = true
	} else {
		groupAFailed = true
		log.WarningLog().Printf("[BacklogLifecycle] CaptureShipSnapshot item=%s pr=%d group=github: prStatus unavailable", item.ID, item.PrNumber)
	}

	// Group B: per-file diff stats, independent of group A's outcome.
	if lastWork != nil && wt != nil {
		stats, statsErr := git.FileStatsBetween(item.RepoPath, wt.BaseCommitSHA, lastWork.LastCommitSha)
		if statsErr != nil {
			groupBFailed = true
			log.WarningLog().Printf("[BacklogLifecycle] CaptureShipSnapshot item=%s pr=%d group=file-stats: %v", item.ID, item.PrNumber, statsErr)
		} else if encoded, jsonErr := json.Marshal(stats); jsonErr != nil {
			groupBFailed = true
			log.WarningLog().Printf("[BacklogLifecycle] CaptureShipSnapshot item=%s pr=%d group=file-stats: marshal: %v", item.ID, item.PrNumber, jsonErr)
		} else {
			encodedStr := string(encoded)
			update.ShippedFileStats = &encodedStr
			anySucceeded = true
		}
	} else {
		groupBFailed = true
		log.WarningLog().Printf("[BacklogLifecycle] CaptureShipSnapshot item=%s pr=%d group=file-stats: worktree/last-work data unavailable", item.ID, item.PrNumber)
	}

	if groupAFailed || groupBFailed {
		captureFailed := true
		update.ShippedSnapshotCaptureFailed = &captureFailed
	}
	if anySucceeded {
		now := time.Now()
		update.ShippedSnapshotAt = &now
	}

	if _, updateErr := storage.UpdateBacklogItem(ctx, item.ID, update, nil); updateErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] CaptureShipSnapshot item=%s pr=%d: UpdateBacklogItem failed: %v", item.ID, item.PrNumber, updateErr)
	}

	return nil
}

// conflictRowState reports whether itemID has an open rework_cap row and the attempt
// counter of its open pr_needs_fix row (0 when there is none or the read fails).
func (l *BacklogLifecycleListener) conflictRowState(ctx context.Context, er *session.EntRepository, itemID string) (reworkCapOpen bool, prAttempts int32) {
	rows, err := er.FindOpenStuckStates(ctx)
	if err != nil {
		return false, 0
	}
	_, reworkCapOpen = backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonReworkCap)
	if row, ok := backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonPRNeedsFix); ok {
		prAttempts = row.RemediationAttempts
	}
	return reworkCapOpen, prAttempts
}

// conflictRetryClock is overridable so tests can step the hourly throttle.
func (l *BacklogLifecycleListener) conflictRetryNow() time.Time {
	if l.conflictRetryClock != nil {
		return l.conflictRetryClock()
	}
	return time.Now()
}

// recordPRFixTrigger writes the pr_fix_trigger marker for a PR-fix decision,
// best-effort and deduped by the repo's marker limiter; it never alters control flow.
func recordPRFixTrigger(ctx context.Context, er *session.EntRepository, itemID string, prNumber int, trigger string) {
	if er == nil {
		return
	}
	if trigger == markerstore.PRFixTriggerUnknown {
		markerstore.NotePRFixTriggerUnknown()
		log.DebugLog().Printf("[BacklogLifecycle] pr_fix_trigger unknown item=%s pr=%d", itemID, prNumber)
	}
	er.RecordFlowMarker(ctx, itemID, markerstore.FlowMarkerPRFixTrigger, trigger, prNumber)
}

// remediatePRFixWithBackoffGate wraps fixSpawner.AutoReopenForPRFix with the
// shared remediation backoff gate (Storage.RemediationDue,
// session/backlog_remediation.go) — the fix for the MAJOR bug flagged in
// docs/tasks/backlog-feature-improvement.md's 2026-07-28 entry:
// ReconcilePRPending's CI-failing/blocked-review/conflict branch (and its
// sibling closed-without-merging branch) called AutoReopenForPRFix directly
// on every ~60s reconciliation tick with no backoff, unlike every other
// remediation call site in this file (autoReopenWithBackoffGate,
// retryPushFailedWithBackoffGate, remediateStaleWorkWithBackoffGate,
// retryOrphanedTriageWithBackoffGate) — a PR that keeps failing CI could get
// a fresh fix session respawned indefinitely.
//
// Mirrors markAbandonedReview's shape (the one other *WithBackoffGate-family
// helper that both opens/refreshes its own row AND dispatches in the same
// call, rather than being fed by a separate periodic detector): MarkStuck
// opens or refreshes the durable pr_needs_fix row for itemID this tick
// (idempotent — a no-op refresh if already open), notifies once on first
// sighting, then RemediationDue gates the actual dispatch. Best-effort
// throughout: MarkStuck/FindOpenStuckStates/RemediationDue errors are
// logged, never returned, and fail OPEN (still attempts the fix) rather than
// silently stranding the item — same rationale as every sibling helper.
//
// Returns attempted=false when the backoff gate is not yet due (or MarkStuck
// determined the item is no longer in pr_pending) — the caller must treat
// this exactly like "nothing happened this tick" and MUST NOT run any
// AutoReopenForPRFix-result-dependent logic (e.g. the closed-branch's
// BUG-040 field-clearing), since nothing was actually attempted.
//
// Before consulting RemediationDue, this checks fixSpawner.HasActiveWorkSession:
// an active session skips the backoff gate entirely for that tick (it always
// steers, never spawns). Only the no-active-session (spawn) path is gated by
// RemediationDue.
//
// conflictOnly (a merge conflict with nothing else wrong) is a cheap mechanical fix, so it
// also gets an hourly retry that outlives the parked state; see conflictRetryMaxAttempts.
func (l *BacklogLifecycleListener) remediatePRFixWithBackoffGate(ctx context.Context, er *session.EntRepository, fixSpawner PRFixSpawner, itemID, itemTitle, fixCtx string, conflictOnly bool) (attempted bool, err error) {
	applied, markErr := er.MarkStuck(ctx, itemID, domain.StuckReasonPRNeedsFix, domain.BacklogStatusPRPending, fixCtx)
	if markErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate MarkStuck item=%s: %v", itemID, markErr)
	}
	if applied {
		rows, findErr := er.FindOpenStuckStates(ctx)
		if findErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate FindOpenStuckStates item=%s: %v", itemID, findErr)
		} else if row, ok := backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonPRNeedsFix); ok && row.NotifiedAt == nil {
			l.notifyAutoRemediating(itemID,
				"PR needs attention",
				fmt.Sprintf("%s — the PR has failing CI, blocking reviews, or a merge conflict. An automated fix attempt will run on the standard backoff schedule.", itemTitle),
				8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
				false, true, // urgent, important — automation is still trying, not yet a dead end
			)
			if _, notifyErr := er.MarkStuckNotified(ctx, itemID, domain.StuckReasonPRNeedsFix); notifyErr != nil {
				log.WarningLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate MarkStuckNotified item=%s: %v", itemID, notifyErr)
			}
		}
	}

	// Bypass the backoff gate entirely for the steer path: steering an
	// already-active session has its own tighter, content-aware throttle
	// (5-min cooldown + reason-signature dedup, two-tick conflict debounce)
	// and can't create a duplicate session, so it must not be slowed by the
	// 30m->72h backoff that exists solely to prevent a spawn storm on the
	// no-active-session branch. active is threaded into
	// AutoReopenForPRFixWithKnownSession below rather than discarded, so
	// this decision and that call's steer-vs-spawn decision share one query.
	active, activeErr := fixSpawner.HasActiveWorkSession(ctx, itemID)
	if activeErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate HasActiveWorkSession item=%s: %v", itemID, activeErr)
		// fail open — fall through to the due-gated path below, same rationale
		// as every other best-effort check in this function.
	} else if active != nil {
		log.InfoLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate item=%s: active session found, steering unconditionally (bypassing backoff gate)", itemID)
		steerErr := fixSpawner.AutoReopenForPRFixWithKnownSession(ctx, itemID, fixCtx, active)
		if errors.Is(steerErr, ErrPRFixPromptHeld) {
			return false, nil
		}
		return true, steerErr
	}
	if dispatchHeld(ctx, fixSpawner, itemID) {
		return false, nil
	}

	due, justParked, gateErr := l.storage.RemediationDue(ctx, itemID, domain.StuckReasonPRNeedsFix)
	if gateErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate RemediationDue item=%s: %v", itemID, gateErr)
		due = true // fail open — see autoReopenWithBackoffGate's identical rationale
	}
	// A conflict-only PR is a cheap, mechanical fix that must not park behind the
	// 5-attempt/7-day budget meant for failing CI: it gets an hourly retry instead, for
	// at most conflictRetryMaxAttempts consecutive grants. The override stands down once
	// a rework_cap row is open or the attempts are spent; the normal parked behaviour and
	// its "needs manual attention" notice then apply.
	overrideActive, grantedHere := false, false
	if capOpen, prAttempts := l.conflictRowState(ctx, er, itemID); conflictOnly && !capOpen {
		switch l.conflictRetries.Take(itemID, l.conflictRetryNow(), conflictretry.ConflictRetryInterval, prAttempts) {
		case conflictretry.ConflictRetryGranted:
			overrideActive, grantedHere, due = true, true, true
		case conflictretry.ConflictRetryThrottled:
			overrideActive = true
		case conflictretry.ConflictRetryExhausted:
			if l.conflictRetries.MarkExhaustedNotified(itemID) {
				l.notify(itemID,
					"Auto-rework paused",
					conflictretry.ConflictExhaustionMessage(itemTitle, l.conflictRetries.SessionsRan(itemID), l.conflictRetries.FailedStarts(itemID)),
					8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
					true, true, // urgent, important — automated retry gave up; a genuine dead end
				)
			}
		}
	} else if !conflictOnly {
		l.conflictRetries.Clear(itemID)
	}
	// While the override is retrying, the row being parked is not a dead end.
	if justParked && !overrideActive {
		l.notify(itemID,
			"Auto-rework paused",
			fmt.Sprintf("%s — automated PR-fix retry has been attempted %d times over an extended period without resolving. It now needs manual attention; use Reset to try again automatically.", itemTitle, session.MaxRemediationAttempts),
			8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			true, true, // urgent, important — automated retry gave up; a genuine dead end
		)
	}
	if !due {
		log.InfoLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate item=%s: pr_needs_fix remediation backoff not yet due, skipping fix spawn", itemID)
		return false, nil
	}

	// Trigger-source tag (webhook vs poller-tick) at the single funnel both
	// ReconcilePRPending's 60s-tick loop and TriggerPRFixForEvent's on-demand call
	// share for an actual fix attempt — the data point AC8's "% triggered by webhook
	// vs poller" measurement needs, since TriggerFireEvent alone only ever sees the
	// webhook side (the poller never writes to that table, by design — AC3).
	log.InfoLog().Printf("[BacklogLifecycle] remediatePRFixWithBackoffGate item=%s: attempting fix (trigger_source=%s)", itemID, prFixTriggerSourceFrom(ctx))

	// The known-session form (nil here) reports a hold if a session appeared since the check above.
	fixErr := fixSpawner.AutoReopenForPRFixWithKnownSession(ctx, itemID, fixCtx, nil)
	held := errors.Is(fixErr, ErrPRFixPromptHeld)
	if grantedHere {
		if fixErr != nil {
			l.conflictRetries.Refund(itemID) // no session started: don't spend the attempt budget
		} else {
			l.conflictRetries.ConfirmStarted(itemID)
		}
	}
	if held {
		return false, nil
	}
	return true, fixErr
}

// resetPRFixPromptBudget records that a PR recovered, so a later failure gets a
// fresh prompt cap. It writes only when prompts were sent since the last reset.
func resetPRFixPromptBudget(ctx context.Context, er *session.EntRepository, itemID string, prNumber int) {
	markers, err := er.ListFlowMarkersForItem(ctx, itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] read PR-fix prompts item=%s: %v", itemID, err)
		return
	}
	if len(markers) == 0 || strings.HasPrefix(markers[len(markers)-1].Value, markerstore.PRFixPromptResetPrefix) {
		return
	}
	er.RecordFlowMarker(ctx, itemID, markerstore.FlowMarkerPRFixPrompt, markerstore.PRFixPromptResetPrefix+uuid.New().String(), prNumber)
}

// withCommentOnlyPrompt tags ctx when new comments are the PR's only problem.
func withCommentOnlyPrompt(ctx context.Context, status *git.PRStatus, addressedAt *time.Time) context.Context {
	if status.CIFailing || status.HasBlockingReviews || status.HasConflicts {
		return ctx
	}
	return markerstore.WithCommentPrompt(ctx, status.FeedbackAuthorsSince(addressedAt), status.LatestFeedbackAt)
}

// resolveSteerFailedOnRecovery leaves a spent comment cap open: a healthy PR
// does not mean the owner has read the comments handed to them. Any other cap is
// refunded by recovery, so its line goes.
func (l *BacklogLifecycleListener) resolveSteerFailedOnRecovery(ctx context.Context, er *session.EntRepository, itemID string) {
	row, open, err := l.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonSteerFailed)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] read steer_failed item=%s: %v", itemID, err)
		return
	}
	if !open {
		return
	}
	comments, other := markerstore.SplitPromptCaps(row.Context)
	switch {
	case comments == "":
		l.resolveStuckLogged(ctx, er, itemID, domain.StuckReasonSteerFailed, "ReconcilePRPending/healthy")
	case other != "":
		if _, err := l.storage.MarkStuck(ctx, itemID, domain.StuckReasonSteerFailed, domain.BacklogStatusPRPending, comments); err != nil {
			log.WarningLog().Printf("[BacklogLifecycle] drop refunded prompt cap item=%s: %v", itemID, err)
		}
	}
}

// reconcilePRPendingItem runs ReconcilePRPending's per-item reconciliation logic for
// exactly one item, on demand. Extracted (ADR-002) so a webhook-triggered caller
// (TriggerPRFixForEvent) can invoke the identical logic for a single item without
// duplicating it or waiting for ReconcilePRPending's next 60s tick. This is a pure
// move of the loop body previously inlined in ReconcilePRPending — every `continue`
// became a `return` — with zero behavior change.
//
//nolint:gocognit,gocyclo,funlen // pre-existing complexity relocated verbatim from ReconcilePRPending
func (l *BacklogLifecycleListener) reconcilePRPendingItem(ctx context.Context, er *session.EntRepository, item *ent.BacklogItem) {
	if item.PrNumber == 0 || item.PrURL == "" {
		return
	}
	repoPath := item.RepoPath
	if repoPath == "" {
		return
	}
	g := l.getPRPendingCheckerFactory()(repoPath, item.PrURL)

	// Tag outbound GitHub calls with the same trigger source already recorded
	// on ctx (ReconcilePRPending's 60s tick vs. TriggerPRFixForEvent's
	// webhook-driven call — see prFixTriggerSourceFrom's doc comment), so
	// they're attributable by github.CallOrigin too, not just the AC8
	// fix-attempt log.
	ghOrigin := github.OriginPRStatusPoller
	if prFixTriggerSourceFrom(ctx) == prFixTriggerSourceWebhook {
		ghOrigin = github.OriginWebhookReconcile
	}
	ghCtx := github.WithGitHubCallOrigin(ctx, ghOrigin)

	// 1. Check if the PR has been merged → done.
	merged, mergedErr := g.IsPRMerged(ghCtx, item.PrNumber)
	if mergedErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending IsPRMerged item=%s pr=%d: %v", item.ID, item.PrNumber, mergedErr)
		return
	}
	if merged {
		l.conflictRetries.Clear(item.ID.String())
		// Merged supersedes the hold; the merged path reports its own refusals.
		l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRLandedHeld, "ReconcilePRPending/merged")
		// Capture the durable ship snapshot (GitHub PR/CI/review state +
		// per-file diff stats) synchronously, before the done transition —
		// never as a background goroutine — so the data is written before
		// the worktree is eligible for cleanup (Story 3.3.1). prStatus is
		// fetched here at the merge-detection point specifically for the
		// snapshot; a fetch error is passed through as prStatus == nil
		// rather than skipping capture entirely, since CaptureShipSnapshot
		// treats a nil prStatus as "group A already failed" and still
		// captures group B (file stats) independently.
		snapshotPRStatus, snapshotStatusErr := g.GetPRStatus(ghCtx, item.PrNumber)
		if snapshotStatusErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending GetPRStatus (ship snapshot) item=%s pr=%d: %v", item.ID, item.PrNumber, snapshotStatusErr)
			snapshotPRStatus = nil
		}

		itemData := backlogstore.BacklogItemToData(item)

		var lastWork *backlogdto.ItemSessionSummary
		if sessions, sessErr := l.storage.ListItemSessions(ctx, item.ID.String()); sessErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending ListItemSessions (ship snapshot) item=%s: %v", item.ID, sessErr)
		} else {
			for i := range sessions {
				// Ascending by CreatedAt (ListItemSessions' query order) —
				// keep overwriting so this ends up holding the *most
				// recent* work session, mirroring
				// backlogsvc/steer/ship_status.go.
				if sessions[i].Role == instance.SessionRoleWork {
					lastWork = &sessions[i]
				}
			}
		}

		var wt *domain.GitWorktreeData
		if lastWork != nil {
			if wtData, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWork.SessionUUID); wtErr != nil {
				log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending GetWorktreeDataBySessionUUID (ship snapshot) item=%s session=%s: %v", item.ID, lastWork.SessionUUID, wtErr)
			} else {
				wt = &wtData
			}
		}

		// Story 6 guard (adversarial-review.md's Blocker): re-verify, via a
		// live GitHub lookup, that PR #item.PrNumber's head branch still
		// matches this item's currently-tracked branch before treating the
		// merge as this item's own and auto-completing it. No recorded
		// ownership evidence is treated identically to a definitive mismatch
		// — fail closed.
		own := prOwnershipFor(lastWork, wt)
		matches, verifyErr := l.verifyPRBelongsToItem(ghCtx, item.RepoPath, item.PrURL, own, item.PrNumber)
		if verifyErr != nil && github.IsTransientRequestError(verifyErr) {
			// A rate-limit/admission-control rejection means the ownership
			// lookup was never sent — it says nothing about whether PR
			// #item.PrNumber is actually this item's. Treating it as a
			// negative verdict would call markMergedPRUnverified and
			// permanently strand the item (that stuck state never
			// auto-resolves without manual intervention), even though a
			// later tick's retry would very likely succeed once headroom
			// frees up. Retry next tick instead, exactly like the
			// IsPRMerged check above.
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: ownership re-verification for merged PR #%d deferred (%v) — retrying next tick", item.ID, item.PrNumber, verifyErr)
			return
		}
		if verifyErr != nil || !matches {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: merged PR #%d can't be verified as this item's — skipping auto-done transition (%s, verifyErr=%v, matched=%t; was it attached via report_pr_created's override_reason path?)", item.ID, item.PrNumber, own, verifyErr, matches)
			l.markMergedPRUnverified(ctx, er, item, own, verifyErr)
			return
		}

		if l.holdMergedPRPendingItem(ctx, er, item) {
			return
		}

		if capErr := CaptureShipSnapshot(ctx, l.storage, &itemData, snapshotPRStatus, lastWork, wt); capErr != nil {
			// CaptureShipSnapshot always returns nil today; this branch
			// exists defensively in case that contract ever changes, and
			// must never block the done transition below.
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending CaptureShipSnapshot item=%s pr=%d: %v", item.ID, item.PrNumber, capErr)
		}

		precondition := &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusPRPending)}
		if _, transErr := l.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
			Caller: domain.CallerReconcilePRPendingMerge, ItemID: item.ID.String(), To: domain.BacklogStatusDone, Precondition: precondition, TriggeredBy: instance.TriggeredBySystem,
		}); transErr != nil {
			// A gate denial is reported once by the gate; the item stays pr_pending and is retried next tick.
			logSystemTransitionFailure("ReconcilePRPending done", item.ID.String(), domain.BacklogStatusDone, transErr)
			// PR #%d is already confirmed merged — the item is left at
			// pr_pending with nothing else surfacing this until the next
			// tick retries it.
			l.notifyTransitionFailed(item.ID.String(), item.Title, fmt.Sprintf("PR #%d was confirmed merged but the item's transition to done failed", item.PrNumber), transErr)
		} else {
			log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s → done (PR #%d merged)", item.ID, item.PrNumber)
			// Synchronous cleanup so this internal (system-driven) done
			// transition doesn't depend solely on the 60s
			// reconcileTerminalItemSessions safety-net sweep — matches the
			// manual TransitionBacklogItemStatus RPC path's existing
			// behavior. See WorktreeCleaner's doc comment.
			l.cleanupTerminalItemSync(ctx, item.ID.String())
			// The item just reached done — resolve pr_ready_unmerged
			// immediately (Task 2.1.5a) rather than waiting for the
			// self-heal sweep's next tick.
			l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRReadyUnmerged, "ReconcilePRPending")
			l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRNeedsFix, "ReconcilePRPending")
			// The PR is merged, so ship.md's "must still exist for a
			// possible one-shot /backlog/ship re-invocation" constraint
			// (see CleanupSlashCommands' doc comment) no longer applies —
			// PR-merge is A safe point for scaffolding cleanup (see also
			// cleanupItemWorktreesExcept's archive/reopen/tombstone call
			// site). Best-effort: the worktree directory is often already
			// gone by now (Instance.Kill/Pause deletes it independently),
			// in which case these are no-ops.
			if wt != nil && wt.WorktreePath != "" {
				if cleanupErr := pipeline.CleanupBacklogContextFile(wt.WorktreePath); cleanupErr != nil {
					log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending CleanupBacklogContextFile item=%s: %v", item.ID, cleanupErr)
				}
				if cleanupErr := pipeline.CleanupSlashCommands(wt.WorktreePath); cleanupErr != nil {
					log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending CleanupSlashCommands item=%s: %v", item.ID, cleanupErr)
				}
			}
		}
		return
	}

	// 2. PR still open — check CI status and reviews.
	prStatus, statusErr := g.GetPRStatus(ghCtx, item.PrNumber)
	if statusErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending GetPRStatus item=%s pr=%d: %v", item.ID, item.PrNumber, statusErr)
		return
	}

	fixSpawner := l.getPRFixSpawner()

	// 2b. Closed without merging (human rejected it) — IsPRMerged already returned
	// false above, and without this check a closed PR reads identically to a
	// healthy open one (no failing CI, no blocking review, no conflict), so the
	// loop below would poll it forever. Clear the cached PR fields so the next
	// pushAndCreatePR call creates a fresh PR instead of reusing the closed one.
	if prStatus.IsClosed {
		// Before assuming a closed-without-merging PR means the item's own
		// code needs fixing, check whether its work already landed on main
		// through some other path — the same BUG-032 shape, recurring: a PR
		// can be closed (by a human, or by an autonomous session itself,
		// e.g. running `gh pr close` directly from the worktree, bypassing
		// this reconciler entirely) specifically because it was already
		// superseded, not because it's broken. Without this check here,
		// AutoReopenForPRFix below would spawn a wasted rework cycle for
		// work that's already shipped — exactly the waste BUG-032 fixed for
		// the CI-failing/blocked/conflicting branch below, but missed for
		// this sibling "closed" branch. See BUG-036.
		supersededItemData := backlogstore.BacklogItemToData(item)
		if superseded := l.closeIfSupersededByMain(ctx, g, &supersededItemData); superseded {
			return
		}
		l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRLandedHeld, "ReconcilePRPending/closed")

		closedPrURL, closedPrNum := item.PrURL, item.PrNumber
		l.conflictRetries.Clear(item.ID.String())
		// A closed-without-merging PR can never be pr_ready_unmerged again
		// under this pr_number; resolve immediately regardless of whether
		// the reopen below succeeds (self-heal would also catch this
		// once/if the status moves off pr_pending, but that may not
		// happen if no PRFixSpawner is configured below).
		l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRReadyUnmerged, "ReconcilePRPending/closed")
		if fixSpawner == nil {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: PR #%d closed without merging but no PRFixSpawner configured", item.ID, closedPrNum)
			return
		}
		matches, verifyErr := l.verifyPRAssociation(ctx, item.ID.String(), item.RepoPath, closedPrURL, closedPrNum)
		verified := verifyErr == nil && matches
		if l.holdUnverifiedCrossRepoPR(ctx, er, item, closedPrURL, verified, verifyErr) {
			return
		}
		fixCtx := fmt.Sprintf("PR #%d (%s) was closed without merging. Investigate why, address any concerns, and open a fresh PR.", closedPrNum, closedPrURL)
		if !verified {
			fixCtx = unverifiedPRAssociationDisclaimer + fixCtx
		}
		log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s → in_progress: PR #%d closed without merging", item.ID, closedPrNum)
		recordPRFixTrigger(ctx, er, item.ID.String(), closedPrNum, markerstore.PRFixTriggerClosed)
		attempted, fixErr := l.remediatePRFixWithBackoffGate(ctx, er, fixSpawner, item.ID.String(), item.Title, fixCtx, false)
		if !attempted {
			// Backoff not yet due — same as before this fix existed for a
			// call that never happened: nothing was attempted, so nothing
			// downstream (the BUG-040 field-clearing below) applies. Retry
			// on a later tick once the gate opens.
			return
		}
		if fixErr != nil {
			// Do NOT clear the PR fields below — see BUG-040. A failed
			// reopen leaves the item in pr_pending; keeping the closed
			// PR's fields intact means the item is still visible/retryable
			// (and, once the pr_pending_no_pr detector below lands, would
			// have been caught even if this ordering fix regressed).
			log.ErrorLog().Printf("[BacklogLifecycle] ReconcilePRPending AutoReopenForPRFix (closed) item=%s: %v", item.ID, fixErr)
			return
		}

		// BUG-040: only clear the stale PR reference once AutoReopenForPRFix
		// is confirmed to have actually transitioned the item off
		// pr_pending. AutoReopenForPRFix has legitimate no-op paths (an
		// active work session already running, the rework cap) that return
		// nil without transitioning anything — clearing unconditionally
		// here (the pre-fix behavior) produced exactly this bug's dead end:
		// pr_pending with no PR reference and nothing left to retry, since
		// FindPRPendingItems' PrNumberGT(0) filter then excludes the item
		// from every future tick of this very function.
		refreshed, refreshErr := l.storage.GetBacklogItem(ctx, item.ID.String())
		if refreshErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending re-fetch after AutoReopenForPRFix (closed) item=%s: %v", item.ID, refreshErr)
			return
		}
		if domain.BacklogStatus(refreshed.Status) == domain.BacklogStatusPRPending {
			// A no-op guard fired inside AutoReopenForPRFix — leave the
			// closed PR reference in place so this is retried on a later
			// tick instead of being silently lost.
			log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: AutoReopenForPRFix (closed) left item in pr_pending; not clearing PR fields", item.ID)
			return
		}

		emptyURL, zeroNum := "", 0
		if _, updateErr := l.storage.UpdateBacklogItem(ctx, item.ID.String(), backlogdto.BacklogItemUpdate{
			PrURL:                      &emptyURL,
			PrNumber:                   &zeroNum,
			ClearPrFeedbackAddressedAt: true,
		}, nil); updateErr != nil {
			log.ErrorLog().Printf("[BacklogLifecycle] ReconcilePRPending clear closed PR fields item=%s: %v", item.ID, updateErr)
		}
		return
	}

	// hasNewFeedback is true only when there's substantive PR review
	// feedback (a COMMENTED review or plain comment) newer than the
	// per-item dedup watermark — so already-addressed feedback never
	// re-triggers a fix session on a later tick.
	hasNewFeedback := prStatus.HasReviewFeedback &&
		(item.PrFeedbackAddressedAt == nil || prStatus.LatestFeedbackAt.After(*item.PrFeedbackAddressedAt))

	if !prStatus.CIFailing && !prStatus.HasBlockingReviews && !prStatus.HasConflicts && !hasNewFeedback {
		// PR is open and healthy — wait for merge. Story 2.1.1: flag it
		// pr_ready_unmerged once it's been solo-ready (stuck.PRReadyToMergeSolo)
		// past the threshold, using ONLY the already-fetched prStatus — no
		// second GitHub API call. Deliberately NOT gated on
		// github.DerivePRPriority(info)==PRPriorityReady, which requires
		// ApprovedCount>0 and is a permanent false-negative on a
		// self-authored single-user PR (pre-mortem F1; see
		// session/backlog/stuck/decisions.go stuck.PRReadyToMergeSolo doc).
		info := &github.PRInfo{
			State:                 "open",
			IsDraft:               prStatus.IsDraft,
			ChangesRequestedCount: prStatus.ChangesRequestedCount,
			Mergeable:             prStatus.Mergeable,
			ApprovedCount:         prStatus.ApprovedCount,
		}
		if prStatus.CIFailing {
			info.CheckConclusion = "failure"
		} else if prStatus.CIPending {
			// "" means "no CI configured" to stuck.PRReadyToMergeSolo; running CI is not ready.
			info.CheckConclusion = "pending"
		}

		if stuck.PRReadyToMergeSolo(info) {
			l.markPRReadyUnmerged(ctx, er, item.ID.String(), item.Title)
		} else {
			l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRReadyUnmerged, "ReconcilePRPending")
		}
		// Poll-shaped resolve (pre-mortem F2): the PR is healthy again
		// while the item is still pr_pending — a same-status clear
		// selfHealStuck structurally cannot see (mirrors the
		// PRReadyUnmerged handling immediately above).
		l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRNeedsFix, "ReconcilePRPending/healthy")
		// UNKNOWN mergeability and running CI are not recoveries: releasing on
		// them would re-notify when the same hold comes back.
		if prStatus.Mergeable == "MERGEABLE" && !prStatus.CIPending {
			l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRLandedHeld, "ReconcilePRPending/healthy")
			// Undelivered feedback never gets here (hasNewFeedback), so a standing comment does not block this.
			l.resolveSteerFailedOnRecovery(ctx, er, item.ID.String())
			resetPRFixPromptBudget(ctx, er, item.ID.String(), item.PrNumber)
			l.landedTold.Delete(landedToldKey(item.ID.String(), item.PrNumber))
		}
		l.ciReruns.clear(item.ID.String())
		// Only a known-clean PR resets the conflict throttle: GitHub reports UNKNOWN while
		// it recomputes mergeability, and a conflicting PR flapping DIRTY/UNKNOWN must not
		// earn a fresh attempt on every flip.
		if prStatus.Mergeable == "MERGEABLE" {
			l.conflictRetries.Clear(item.ID.String())
		}
		return
	}

	// Poll-shaped resolve (else-branch, pre-mortem F2): the PR just
	// became CI-failing/blocked/conflicting while the item is still
	// pr_pending — a same-status clear the status-anchored self-heal
	// sweep structurally cannot see.
	l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRReadyUnmerged, "ReconcilePRPending/unhealthy")

	// 2c. Before spawning another "fix the PR" rework cycle, check whether this
	// item's own work already landed on main through some other path (BUG-032:
	// live incident where a PR kept failing CI/showing conflicts purely because
	// it had drifted stale behind an already-shipped fix — not because its own
	// code was wrong — and each "fix" cycle wasted a full rework+review round
	// against an empty/irrelevant diff before a human-equivalent check finally
	// caught it). Reuses the same IsCommitOnMain trust boundary
	// GetBacklogItemShipStatus already relies on elsewhere in this codebase for
	// "did this item's code actually ship" — not a new, less-verified standard.
	supersededItemData := backlogstore.BacklogItemToData(item)
	if superseded := l.closeIfSupersededByMain(ctx, g, &supersededItemData); superseded {
		return
	}
	l.resolveStuckLogged(ctx, er, item.ID.String(), domain.StuckReasonPRLandedHeld, "ReconcilePRPending/not-held")

	// 2d. CI is the only problem and every failing test is outside this PR's
	// diff: a free `gh run rerun --failed` first, fix session only if it fails again.
	_, crossRepo := repopath.CrossRepoPR(item.PrURL, repoPath)
	if !crossRepo && prStatus.CIFailing && !prStatus.HasBlockingReviews && !prStatus.HasConflicts && !hasNewFeedback {
		if runIDs, allActions := prStatus.FailedRunIDs(); allActions &&
			l.maybeFlakyCheckRerun(ctx, item.ID.String(), item.RepoPath, item.PrNumber, runIDs) {
			return
		}
	}

	// 3. CI failure, review changes requested, or merge conflict → spawn fix session.
	if fixSpawner == nil {
		log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: CI/review issues found but no PRFixSpawner configured", item.ID)
		return
	}
	matches, verifyErr := l.verifyPRAssociation(ctx, item.ID.String(), item.RepoPath, item.PrURL, item.PrNumber)
	verified := verifyErr == nil && matches
	if l.holdUnverifiedCrossRepoPR(ctx, er, item, item.PrURL, verified, verifyErr) {
		return
	}
	fixCtx := fmt.Sprintf("PR #%d (%s) needs fixes:\n\n%s", item.PrNumber, item.PrURL, prStatus.FeedbackText)
	if !verified {
		fixCtx = unverifiedPRAssociationDisclaimer + fixCtx
	}
	log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s → in_progress for PR fix (CI=%v, reviews=%v, conflict=%v, feedback=%v)",
		item.ID, prStatus.CIFailing, prStatus.HasBlockingReviews, prStatus.HasConflicts, hasNewFeedback)

	if hasNewFeedback {
		logFeedbackBatchCoverage(item.ID.String(), prStatus)
		ctx = withCommentOnlyPrompt(ctx, prStatus, item.PrFeedbackAddressedAt)
	}

	conflictOnly := prStatus.HasConflicts && !prStatus.CIFailing && !prStatus.HasBlockingReviews && !hasNewFeedback
	recordPRFixTrigger(ctx, er, item.ID.String(), item.PrNumber,
		markerstore.ClassifyPRFixTrigger(prStatus.CIFailing, prStatus.HasConflicts, prStatus.HasBlockingReviews, hasNewFeedback))
	attempted, fixErr := l.remediatePRFixWithBackoffGate(ctx, er, fixSpawner, item.ID.String(), item.Title, fixCtx, conflictOnly)
	if fixErr != nil {
		log.ErrorLog().Printf("[BacklogLifecycle] ReconcilePRPending AutoReopenForPRFix item=%s: %v", item.ID, fixErr)
	} else if attempted && hasNewFeedback {
		watermark := prStatus.LatestFeedbackAt
		if _, updateErr := l.storage.UpdateBacklogItem(ctx, item.ID.String(), backlogdto.BacklogItemUpdate{
			PrFeedbackAddressedAt: &watermark,
		}, nil); updateErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending persist PrFeedbackAddressedAt item=%s: %v", item.ID, updateErr)
		} else {
			log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s PrFeedbackAddressedAt advanced to %s (PR #%d)", item.ID, watermark.Format(time.RFC3339), item.PrNumber)
		}
	}
}

// holdMergedPRPendingItem is the reader:backlog verdict-and-hold consumer for a
// pr_pending item whose tracked PR IsPRMerged says is merged: the verdict must be
// Done from the state rows (another open or unknown PR keeps the item pending), and a
// live current-round work session holds it until idle, ended or LiveWorkMaxHold.
// True means leave the item as it is this pass. Flag off: false (today's path).
func (l *BacklogLifecycleListener) holdMergedPRPendingItem(ctx context.Context, er *session.EntRepository, item *ent.BacklogItem) bool {
	if !l.backlogReaderEnabled() {
		return false
	}
	verdict, err := l.itemVerdictAfterMerge(ctx, er, item.ID.String(), item.PrURL, item.PrNumber)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s verdict unreadable, holding: %v", item.ID, err)
		return true
	}
	if verdict != prset.ItemVerdictDone {
		log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s: tracked PR #%d merged but the item PR set verdict is %v — staying pr_pending", item.ID, item.PrNumber, verdict)
		return true
	}
	return l.holdMergedItemForLiveWork(ctx, er, item.ID.String(), item.Title)
}

// ReconcilePRPending polls items in pr_pending status. It transitions to done
// when the PR is merged, and spawns a fix session when CI fails or reviewers
// request changes.
func (l *BacklogLifecycleListener) ReconcilePRPending(ctx context.Context, er *session.EntRepository) {
	items, err := er.FindPRPendingItems(ctx)
	if err != nil {
		log.ErrorLog().Printf("[BacklogLifecycle] ReconcilePRPending query error: %v", err)
		return
	}
	for _, item := range items {
		l.reconcilePRPendingItem(ctx, er, item)
		l.syncItemPRMirror(ctx, er, item.ID.String())
	}
}

// backlogReaderEnabled reports whether the reader:backlog scope is effective;
// tests install backlogReaderOverride instead of writing config.
func (l *BacklogLifecycleListener) backlogReaderEnabled() bool {
	if l.backlogReaderOverride != nil {
		return l.backlogReaderOverride()
	}
	return config.SessionMultiPR(config.SessionMultiPRScopeBacklog)
}

// syncItemPRMirror ends each ReconcilePRPending pass for an item by letting
// pr_number/pr_url follow the derived PR set, so a session-link change (such as
// discovery on the current round) lands within one tick. Off with reader:backlog.
func (l *BacklogLifecycleListener) syncItemPRMirror(ctx context.Context, er *session.EntRepository, itemID string) {
	if !l.backlogReaderEnabled() {
		return
	}
	if _, err := er.RecomputeItemPRMirror(ctx, itemID); err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s mirror recompute: %v", itemID, err)
	}
}

// findPRPendingItemForEvent resolves (repo, prNumber) to a tracked pr_pending
// BacklogItem, matching on the PR number AND the repo's host, owner and name
// (a PR number collision across two different tracked repos must not match).
func findPRPendingItemForEvent(ctx context.Context, er *session.EntRepository, repo github.RepoRef, prNumber int) (*ent.BacklogItem, bool) {
	items, err := er.FindPRPendingItems(ctx)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] findPRPendingItemForEvent FindPRPendingItems: %v", err)
		return nil, false
	}
	for _, item := range items {
		if item.PrNumber != prNumber {
			continue
		}
		ref, refErr := repopath.ResolvePRRepo(item.PrURL, item.RepoPath)
		if refErr != nil || !ref.IsValid() {
			continue
		}
		if ref.PRKey(prNumber) == repo.PRKey(prNumber) {
			return item, true
		}
	}
	return nil, false
}

// TriggerPRFixForEvent satisfies webhooktrigger.PRFixEventRouter (defined in the
// consuming package, per the `interface-pollution-checklist` skill). It
// looks up the pr_pending item tracking (repo, prNumber) and, if
// found, runs the same per-item reconciliation ReconcilePRPending's 60s tick
// would eventually run for it — see ADR-002 for why the full body (merge
// check included) is reused, not just the CI/review-check half.
// TriggerPRFixForEvent's item lookup runs on the caller's ctx (a fast DB query,
// safe to share the HTTP request's lifetime), but the actual reconciliation is
// dispatched onto l.shutdownCtx in a goroutine rather than run inline. reconcilePRPendingItem
// makes multiple sequential GitHub API calls and can spawn a full session (worktree +
// tmux), which routinely exceeds GitHub's ~10s webhook delivery timeout; running it on
// r.Context() would risk GitHub reporting the delivery failed/retried mid-reconciliation
// and cancelling that work partway through (e.g. AutoReopenForPRFix's "restore original
// notes regardless of spawn outcome" step would itself be cancelled). This mirrors the
// existing async-dispatch shape every other remediation call site in this file already
// uses (e.g. retryPushFailedWithBackoffGate below). matched=true means "a tracked item
// was found and reconciliation was queued," not "reconciliation completed" — consistent
// with fired_success's existing documented scope (see the webhook handler's Observability
// Plan: it was never meant to imply a fix session was spawned).
func (l *BacklogLifecycleListener) TriggerPRFixForEvent(ctx context.Context, repo github.RepoRef, prNumber int) (matched bool, err error) {
	if !l.enabled.Load() {
		return false, nil
	}
	er := l.storage.Repo
	item, found := findPRPendingItemForEvent(ctx, er, repo, prNumber)
	if !found {
		return false, nil
	}
	log.InfoLog().Printf("[BacklogLifecycle] TriggerPRFixForEvent item=%s repo=%s pr=%d: reconciling now (webhook-triggered)", item.ID, repo, prNumber)
	go func() {
		l.reconcilePRPendingItem(withPRFixTriggerSource(l.shutdownCtx, prFixTriggerSourceWebhook), er, item)
	}()
	return true, nil
}

// prFixTriggerSourceKey tags a reconciliation's ctx with which caller triggered it
// (ReconcilePRPending's tick loop vs. TriggerPRFixForEvent's webhook call), so
// remediatePRFixWithBackoffGate's fix-attempt log can distinguish them for AC8's
// webhook-vs-poller metric — TriggerFireEvent rows alone only see the webhook side.
type prFixTriggerSourceKey struct{}

const (
	prFixTriggerSourceWebhook = "webhook"
	prFixTriggerSourcePoller  = "poller"
)

func withPRFixTriggerSource(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, prFixTriggerSourceKey{}, source)
}

// prFixTriggerSourceFrom defaults to "poller" — ReconcilePRPending's loop (the only
// other caller of reconcilePRPendingItem) doesn't tag its ctx, since that's the
// baseline 60s-tick path.
func prFixTriggerSourceFrom(ctx context.Context) string {
	if v, ok := ctx.Value(prFixTriggerSourceKey{}).(string); ok && v != "" {
		return v
	}
	return prFixTriggerSourcePoller
}

// logFeedbackBatchCoverage logs the count and authors of every substantive
// feedback item (commentReviews review + substantive plain comments) included
// in a hasNewFeedback dispatch, but only when the dispatch covers more than
// one — a single-item dispatch needs no extra log line. The timestamp
// watermark this feature uses for dedup advances past the whole batch on
// dispatch, not per-item, so a partially-addressed multi-item batch is
// otherwise silently unresolved forever; this line is the one place an
// operator can discover it happened (pre-mortem.md P1).
func logFeedbackBatchCoverage(itemID string, prStatus *git.PRStatus) {
	authors := prStatus.FeedbackAuthors()
	if len(authors) <= 1 {
		return
	}
	log.InfoLog().Printf("[BacklogLifecycle] ReconcilePRPending item=%s dispatching PR-fix session covering %d feedback item(s) from [%s] — watermark advances to %s regardless of which items the session actually addresses",
		itemID, len(authors), strings.Join(authors, ", "), prStatus.LatestFeedbackAt.Format(time.RFC3339))
}

// markMergedPRUnverified records the refused auto-done transition as a durable
// stuck row and notifies once, so a merged PR the ownership guard can't tie to
// its item is visible to the operator instead of a per-tick log line. Cleared
// by selfHealStuck when the item leaves pr_pending. Best-effort: failures are
// logged, never returned.
func (l *BacklogLifecycleListener) markMergedPRUnverified(ctx context.Context, er *session.EntRepository, item *ent.BacklogItem, own prOwnership, verifyErr error) {
	itemID := item.ID.String()
	detail := fmt.Sprintf("PR #%d is merged but can't be verified as this item's (%s, verifyErr=%v) — mark the item done manually if the PR is its work", item.PrNumber, own, verifyErr)
	applied, err := er.MarkStuck(ctx, itemID, domain.StuckReasonMergedPRUnverified, domain.BacklogStatusPRPending, detail)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markMergedPRUnverified MarkStuck item=%s: %v", itemID, err)
		return
	}
	if !applied {
		return
	}
	rows, findErr := er.FindOpenStuckStates(ctx)
	if findErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markMergedPRUnverified FindOpenStuckStates item=%s: %v", itemID, findErr)
		return
	}
	row, ok := backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonMergedPRUnverified)
	if !ok || row.NotifiedAt != nil {
		return
	}
	l.notify(itemID,
		"Backlog item stuck: merged PR unverified",
		fmt.Sprintf("%s — PR #%d is merged but no recorded branch or commit ties it to this item, so it was not auto-completed. Mark it done manually if the PR is its work.", item.Title, item.PrNumber),
		8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		true, true, // urgent, important — never auto-resolves
	)
	if _, notifyErr := er.MarkStuckNotified(ctx, itemID, domain.StuckReasonMergedPRUnverified); notifyErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markMergedPRUnverified MarkStuckNotified item=%s: %v", itemID, notifyErr)
	}
}

// prOwnership is the durable evidence that a PR belongs to a backlog item:
// the branch names the item's work session is known by, and that session's
// tip commit. A PR matches when its head ref is one of branches or its head
// commit is tipSHA — the SHA path covers rows whose session/worktree rows are
// gone and whose branch was never stamped.
type prOwnership struct {
	branches []string
	tipSHA   string
}

// prOwnershipFor collects lastWork's and wt's ownership evidence. Branches
// are listed with and without BacklogBranchPrefix because older spawns stamped
// the bare slug while the real branch is prefixed. A tip equal to the
// session's base commit is dropped: with no commits of its own it is not
// evidence of anything.
func prOwnershipFor(lastWork *backlogdto.ItemSessionSummary, wt *domain.GitWorktreeData) prOwnership {
	var own prOwnership
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			own.branches = append(own.branches, name)
		}
	}
	addWithPrefix := func(name string) {
		add(name)
		if name != "" && !strings.HasPrefix(name, instance.BacklogBranchPrefix) {
			add(instance.BacklogWorkBranchName(name))
		}
	}
	if lastWork != nil {
		addWithPrefix(lastWork.BranchName)
		if lastWork.LastCommitSha != "" && lastWork.LastCommitSha != lastWork.BaseCommitSha {
			own.tipSHA = lastWork.LastCommitSha
		}
	}
	if wt != nil {
		addWithPrefix(wt.BranchName)
	}
	return own
}

func (o prOwnership) empty() bool { return len(o.branches) == 0 && o.tipSHA == "" }

func (o prOwnership) String() string {
	return fmt.Sprintf("branches=%q tipSHA=%q", o.branches, o.tipSHA)
}

// verifyPRBelongsToItem re-verifies, via a live GitHub lookup, that
// prNumber's head branch or head commit is the item's own — the guard Story 6
// adds in response to adversarial-review.md's Blocker, called immediately
// before closeIfSupersededByMain/ReconcilePRPending/reconcileBouncingItems
// treats item.PrNumber as ground truth for an automated GitHub-mutating or
// completing action. Fails closed: no evidence (own.empty()) returns an error
// without calling the finder, and a finder error also returns false — neither
// is ever read as a verified match. A PR outside repoPath's repo must also be
// authored by this server's own GitHub login.
func (l *BacklogLifecycleListener) verifyPRBelongsToItem(ctx context.Context, repoPath, prURL string, own prOwnership, prNumber int) (bool, error) {
	_, matched, err := l.lookupOwnedPR(ctx, repoPath, prURL, own, prNumber)
	return matched, err
}

// lookupOwnedPR is verifyPRBelongsToItem keeping the looked-up PR, so a caller
// needing more of it does not pay for (or race) a second lookup.
func (l *BacklogLifecycleListener) lookupOwnedPR(ctx context.Context, repoPath, prURL string, own prOwnership, prNumber int) (*github.PRInfo, bool, error) {
	if own.empty() {
		return nil, false, fmt.Errorf("verifyPRBelongsToItem: no branch or tip commit recorded to verify PR #%d against", prNumber)
	}
	info, err := l.getPRByNumberFinder()(ctx, repoPath, prURL, prNumber)
	if err != nil {
		return nil, false, err
	}
	matched := (own.tipSHA != "" && info.HeadSHA == own.tipSHA) || slices.Contains(own.branches, info.HeadRef)
	if !matched {
		return info, false, nil
	}
	if _, cross := repopath.CrossRepoPR(prURL, repoPath); cross {
		self, selfErr := l.authoredBySelf(ctx, prURL, info.Author)
		return info, self, selfErr
	}
	return info, true, nil
}

// unverifiedPRAssociationDisclaimer is prepended (Task 6.3a) to a spawned
// fix session's context whenever verifyPRAssociationForFixSpawn can't
// confirm a PR's head branch still matches the item's tracked branch —
// disclosing that the association is unverified rather than briefing the
// spawned session to investigate/fix it as established fact.
const unverifiedPRAssociationDisclaimer = "NOTE: this PR's association with this backlog item could not be verified (its head branch does not match — or no longer matches — the item's tracked branch, possibly because it was linked via report_pr_created's override_reason path). Confirm this PR is actually relevant to this item's work before investigating or commenting on it. "

// verifyPRAssociationForFixSpawn independently resolves itemIDStr's
// currently-tracked branch (its most recent work session's worktree data,
// mirroring closeIfSupersededByMain's identical session-lookup loop) and
// re-runs verifyPRBelongsToItem against prNumber. Used at Task
// 6.3a's two fixCtx-building call sites in ReconcilePRPending and Task 6.5's
// reconcileBouncingItems done-transition guard — deliberately re-run rather
// than threaded through closeIfSupersededByMain's return value, since that
// function returns false for several reasons unrelated to branch
// verification and its return value alone can't distinguish "guard tripped"
// from "nothing to verify yet" (see plan.md's Task 6.3a rationale). Fails
// closed identically to verifyPRBelongsToItem's own contract: no
// work session, a GetWorktreeDataBySessionUUID error, or the guard itself
// erroring all count as "unverified", never "verified".
func (l *BacklogLifecycleListener) verifyPRAssociationForFixSpawn(ctx context.Context, itemIDStr, repoPath, prURL string, prNumber int) bool {
	matches, err := l.verifyPRAssociation(ctx, itemIDStr, repoPath, prURL, prNumber)
	return err == nil && matches
}

// verifyPRAssociation is verifyPRAssociationForFixSpawn keeping the lookup error.
func (l *BacklogLifecycleListener) verifyPRAssociation(ctx context.Context, itemIDStr, repoPath, prURL string, prNumber int) (bool, error) {
	sessions, sessErr := l.storage.ListItemSessions(ctx, itemIDStr)
	if sessErr != nil {
		return false, sessErr
	}
	var lastWork *backlogdto.ItemSessionSummary
	for i := range sessions {
		// Ascending by CreatedAt (ListItemSessions' query order) — keep
		// overwriting so this ends up holding the *most recent* work
		// session, mirroring the identical pattern elsewhere in this file.
		if sessions[i].Role == instance.SessionRoleWork {
			lastWork = &sessions[i]
		}
	}
	if lastWork == nil {
		return false, nil
	}
	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWork.SessionUUID)
	if wtErr != nil {
		return false, wtErr
	}
	return l.verifyPRBelongsToItem(ctx, repoPath, prURL, prOwnershipFor(lastWork, &wt), prNumber)
}

const (
	// lookupFailedPhrase marks a hold row recorded for a failed lookup, as
	// opposed to a PR confirmed to target another branch.
	lookupFailedPhrase = "could not be looked up"
	// defaultLandedLookupDwell is how long lookups may keep failing before the
	// owner is told: long enough to ride out a rate limit.
	defaultLandedLookupDwell = time.Hour
)

// holdLandedPRIntoOtherBranch parks an item whose commit is on the default branch
// while its PR targets another one: a fix session would merge the default branch
// into that PR and push it.
func (l *BacklogLifecycleListener) holdLandedPRIntoOtherBranch(ctx context.Context, item *backlogdto.BacklogItemData, sha, defaultBranch, prBase string) {
	detail := fmt.Sprintf("commit %s is already on %s but PR #%d targets %q, so the item was not auto-completed and no fix session will be started. Merge the PR (reopening it first if closed), or close it and mark the item done", sha, defaultBranch, item.PrNumber, prBase)
	if l.markLandedPRHeld(ctx, item.ID, detail) {
		l.notifyLandedPRHeldOnce(ctx, item, "PR targets another branch", detail, 0)
	}
}

// deferLandedPR records that a landed item's PR could not be looked up. The next
// sweep retries; falling through could start a fix session for shipped work. A
// confirmed hold is left as recorded.
func (l *BacklogLifecycleListener) deferLandedPR(ctx context.Context, item *backlogdto.BacklogItemData, sha, defaultBranch string, lookupErr error) {
	log.WarningLog().Printf("[BacklogLifecycle] closeIfSupersededByMain item=%s: PR #%d lookup failed (%v) — retrying next tick", item.ID, item.PrNumber, lookupErr)
	if prior, ok, err := l.unresolvedLandedHold(ctx, item.ID); err != nil || (ok && !strings.Contains(prior.Context, lookupFailedPhrase)) {
		return
	}
	detail := fmt.Sprintf("commit %s is already on %s but PR #%d %s (%v); retrying", sha, defaultBranch, item.PrNumber, lookupFailedPhrase, lookupErr)
	if !l.markLandedPRHeld(ctx, item.ID, detail) {
		return
	}
	dwell := l.landedLookupDwell
	if dwell == 0 {
		dwell = defaultLandedLookupDwell
	}
	l.notifyLandedPRHeldOnce(ctx, item, "PR lookup keeps failing", detail, dwell)
}

// markLandedPRHeld opens or refreshes the hold row and reports whether it applied.
func (l *BacklogLifecycleListener) markLandedPRHeld(ctx context.Context, itemID, detail string) bool {
	applied, err := l.storage.MarkStuck(ctx, itemID, domain.StuckReasonPRLandedHeld, domain.BacklogStatusPRPending, detail)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markLandedPRHeld MarkStuck item=%s: %v", itemID, err)
		return false
	}
	if applied {
		// A held PR may be closed, and an earlier fix cycle's row offers a retry.
		l.resolveLandedPRRow(ctx, itemID, domain.StuckReasonPRReadyUnmerged)
		l.resolveLandedPRRow(ctx, itemID, domain.StuckReasonPRNeedsFix)
	}
	return applied
}

// notifyLandedPRHeldOnce notifies for a hold row at least minAge old, once per
// healthy-to-failed transition of the PR: the row can be released and reopened
// without the PR recovering. A row hidden from the open-row query (snoozed, or
// an unreadable table) stays quiet.
func (l *BacklogLifecycleListener) notifyLandedPRHeldOnce(ctx context.Context, item *backlogdto.BacklogItemData, title, detail string, minAge time.Duration) {
	rows, err := l.storage.FindOpenStuckStates(ctx)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] notifyLandedPRHeldOnce FindOpenStuckStates item=%s: %v", item.ID, err)
		return
	}
	row, visible := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonPRLandedHeld)
	if !visible || row.NotifiedAt != nil || time.Since(row.FirstDetectedAt) < minAge {
		return
	}
	if _, told := l.landedTold.LoadOrStore(landedToldKey(item.ID, item.PrNumber), true); told {
		return
	}
	l.notify(item.ID, title, fmt.Sprintf("%s — %s.", item.Title, detail),
		8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		false, true, // urgent, important
	)
	if _, notifyErr := l.storage.MarkStuckNotified(ctx, item.ID, domain.StuckReasonPRLandedHeld); notifyErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] notifyLandedPRHeldOnce MarkStuckNotified item=%s: %v", item.ID, notifyErr)
	}
}

func landedToldKey(itemID string, prNumber int) string {
	return fmt.Sprintf("%s#%d", itemID, prNumber)
}

func (l *BacklogLifecycleListener) unresolvedLandedHold(ctx context.Context, itemID string) (backlogdto.StuckStateHistoryData, bool, error) {
	return l.storage.UnresolvedStuckState(ctx, itemID, domain.StuckReasonPRLandedHeld)
}

// keepLandedHold is closeIfSupersededByMain's answer when it cannot tell whether
// the work landed: an existing hold stands, otherwise the caller goes on.
func (l *BacklogLifecycleListener) keepLandedHold(ctx context.Context, itemID string, cause error) bool {
	_, held, err := l.unresolvedLandedHold(ctx, itemID)
	if err != nil || held {
		log.WarningLog().Printf("[BacklogLifecycle] closeIfSupersededByMain item=%s: landed check inconclusive (%v) — keeping the hold (held=%t, lookupErr=%v)", itemID, cause, held, err)
		return true
	}
	return false
}

func (l *BacklogLifecycleListener) resolveLandedPRRow(ctx context.Context, itemID string, reason domain.StuckReason) {
	if _, err := l.storage.ResolveStuck(ctx, itemID, reason); err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] resolveLandedPRRow item=%s reason=%s: %v", itemID, reason, err)
	}
}

// closeIfSupersededByMain checks whether item's last known work-session commit
// has already landed on mainBranch through some other path (BUG-032: live
// incident where a PR kept failing CI/showing conflicts purely because it had
// drifted stale behind an already-shipped fix — not because its own code was
// wrong — and each "fix" cycle wasted a full rework+review round against an
// empty/irrelevant diff before a manual check finally caught it). Reuses the
// same IsCommitOnMain trust boundary GetBacklogItemShipStatus already relies
// on elsewhere in this codebase for "did this item's code actually ship" —
// this is not a new, less-verified standard, just a new call site for an
// existing one.
//
// Returns true when the caller must do nothing more with this item this tick:
// it was closed out this way, it is held because the PR targets another branch,
// or the PR could not be looked up. Returns false — the caller proceeds with its
// normal path — whenever this can't be determined:
// no work session, no recorded commit SHA, an IsCommitOnMain error, or the
// commit genuinely isn't on main yet.
//
// BUG-047: this check must never run against the session's pre-work base
// commit. That commit is by construction already an ancestor of main, so
// IsCommitOnMain on it is unconditionally true — and until LastCommitSha was
// split from BaseCommitSha and given a live refresh
// (refreshWorkSessionGitActivity), the base SHA was the only value the field
// ever held. Confirmed live 2026-08-05: item d6ddbef3's real fix on branch
// backlog/stapler-squad-fix-idle-reviewer-wedge (PR #342, reviewed and
// CI-green) was closed unmerged as "superseded" against base SHA 1a751723 — an
// unrelated commit from ~24h before that work even started. Hence both the
// resolveLatestWorkCommit call and the explicit BaseCommitSha guard below: the
// guard is the belt to the refresh's braces, so a session whose HEAD cannot be
// resolved this tick can never fall back onto its own base commit and close a
// live PR. Best-effort throughout: secondary
// failures (the GitHub close call, the field clear) are logged, never block
// the done transition, which is the one write that actually matters once the
// commit is confirmed shipped.
func (l *BacklogLifecycleListener) closeIfSupersededByMain(ctx context.Context, checker prPendingChecker, item *backlogdto.BacklogItemData) bool {
	// A commit on the workspace repo's main says nothing about a PR in another repo.
	if _, cross := repopath.CrossRepoPR(item.PrURL, item.RepoPath); cross {
		return false
	}
	sessions, sessErr := l.storage.ListItemSessions(ctx, item.ID)
	if sessErr != nil {
		return l.keepLandedHold(ctx, item.ID, sessErr)
	}
	var lastWork *backlogdto.ItemSessionSummary
	for i := range sessions {
		// Ascending by CreatedAt (ListItemSessions' query order) — keep
		// overwriting so this ends up holding the *most recent* work session,
		// mirroring the identical pattern elsewhere in this file.
		if sessions[i].Role == instance.SessionRoleWork {
			lastWork = &sessions[i]
		}
	}
	if lastWork == nil {
		return false
	}

	// Resolve the session's real current tip rather than trusting a stored
	// field, and refuse to act on the pre-work base commit under any
	// circumstances — see this function's doc comment (BUG-047).
	lastCommitSha := l.resolveLatestWorkCommit(ctx, lastWork.SessionUUID, item.RepoPath)
	if lastCommitSha == "" {
		lastCommitSha = lastWork.LastCommitSha
	}
	if lastCommitSha == "" {
		return l.keepLandedHold(ctx, item.ID, errors.New("no work commit could be resolved"))
	}
	if lastCommitSha == lastWork.BaseCommitSha {
		return false
	}
	// The same resolver authoredWorkAt counts against: checking "landed" against a
	// different branch than "authored" can close a PR over commits that are neither.
	supersedeBranch := git.ResolveDefaultBranchName(item.RepoPath)
	onMain, mainErr := git.IsCommitOnMain(item.RepoPath, supersedeBranch, lastCommitSha)
	if mainErr != nil {
		return l.keepLandedHold(ctx, item.ID, mainErr)
	}
	if !onMain {
		return false
	}
	// The tip differing from the base does not show the session authored it: a
	// `git merge main` fast-forward moves an untouched branch onto main's own
	// commit, and BaseCommitSha is "" on legacy and never-seeded rows (BUG-065,
	// which closed PR #307 against its own spawn-time base).
	authored, authoredErr := l.authoredWork(ctx, item.RepoPath, item.ID, sessions, lastWork, lastCommitSha)
	if authoredErr != nil {
		return l.keepLandedHold(ctx, item.ID, authoredErr)
	}
	if !authored {
		return false
	}

	// Story 6 guard (adversarial-review.md's Blocker): re-verify, via a live
	// GitHub lookup, that PR #item.PrNumber's head branch still matches this
	// item's currently-tracked branch before auto-closing it. Without this,
	// a PR attached via report_pr_created's override_reason path (by
	// construction, a head-branch mismatch) could be auto-closed on the
	// strength of item.PrNumber alone.
	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, lastWork.SessionUUID)
	if wtErr != nil {
		l.deferLandedPR(ctx, item, lastCommitSha, supersedeBranch, wtErr)
		return true
	}
	own := prOwnershipFor(lastWork, &wt)
	info, matches, verifyErr := l.lookupOwnedPR(ctx, item.RepoPath, item.PrURL, own, item.PrNumber)
	if verifyErr != nil {
		l.deferLandedPR(ctx, item, lastCommitSha, supersedeBranch, verifyErr)
		return true
	}
	if !matches {
		log.WarningLog().Printf("[BacklogLifecycle] closeIfSupersededByMain item=%s: PR #%d can't be verified as this item's — skipping auto-close (%s; was it attached via report_pr_created's override_reason path?)", item.ID, item.PrNumber, own)
		return false
	}

	// Landing on supersedeBranch says nothing about a PR into another branch (a
	// hotfix into a release branch, say). An unknown base reads as another branch.
	if info.BaseRef != supersedeBranch {
		l.holdLandedPRIntoOtherBranch(ctx, item, lastCommitSha, supersedeBranch, info.BaseRef)
		return true
	}

	log.WarningLog().Printf("[BacklogLifecycle] closeIfSupersededByMain item=%s: last commit %s is already on %s — PR #%d is superseded, closing instead of spawning another fix cycle",
		item.ID, lastCommitSha, supersedeBranch, item.PrNumber)

	closeComment := fmt.Sprintf(
		"Closing as superseded: this branch's last known commit (%s) is already present on %s, so this item's work has already shipped through another path. No further fix is needed here.",
		lastCommitSha, supersedeBranch)
	if closeErr := checker.ClosePR(ctx, item.PrNumber, closeComment); closeErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] closeIfSupersededByMain ClosePR item=%s pr=%d: %v", item.ID, item.PrNumber, closeErr)
		// Still proceed — the item's code is on main regardless of whether the
		// close-comment API call itself succeeded.
	}

	// Nothing is left to hold or fix once the superseded PR is closed.
	l.resolveLandedPRRow(ctx, item.ID, domain.StuckReasonPRLandedHeld)
	l.resolveLandedPRRow(ctx, item.ID, domain.StuckReasonPRNeedsFix)

	closedPrNum := item.PrNumber
	precondition := &backlogdto.BacklogItemPrecondition{
		ExpectedStatus: string(domain.BacklogStatusPRPending),
		Note: fmt.Sprintf("self-heal: PR #%d closed as superseded — commit %s already on %s",
			closedPrNum, lastCommitSha, supersedeBranch),
	}
	if _, transErr := l.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
		Caller: domain.CallerCloseSupersededPR, ItemID: item.ID, To: domain.BacklogStatusDone, Precondition: precondition, TriggeredBy: instance.TriggeredBySystem,
	}); transErr != nil {
		logSystemTransitionFailure("closeIfSupersededByMain done", item.ID, domain.BacklogStatusDone, transErr)
		// The item keeps its PR so the next sweep retries; a fix session has nothing to do.
		return true
	}
	emptyURL, zeroNum := "", 0
	if _, updateErr := l.storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{
		PrURL:    &emptyURL,
		PrNumber: &zeroNum,
	}, nil); updateErr != nil {
		log.ErrorLog().Printf("[BacklogLifecycle] closeIfSupersededByMain clear PR fields item=%s: %v", item.ID, updateErr)
	}
	l.cleanupTerminalItemSync(ctx, item.ID)

	l.notify(item.ID,
		"Backlog item already shipped — stale PR closed",
		fmt.Sprintf("%s — PR #%d had fallen behind an already-shipped fix; closed as superseded and marked done automatically.", item.Title, closedPrNum),
		10,           // sessionv1.NotificationType_NOTIFICATION_TYPE_INFO
		false, false, // urgent, important — already resolved automatically, purely informational
	)
	return true
}

// markPRReadyUnmerged marks/refreshes the durable pr_ready_unmerged row for
// itemID and notifies once it has been solo-ready (stuck.PRReady) past
// stuck.PRReadyThreshold — DB-backed notify-once dedup via notified_at, and
// first_detected_at survives restarts (unlike a process-uptime timer).
// Best-effort: errors are logged, never returned.
func (l *BacklogLifecycleListener) markPRReadyUnmerged(ctx context.Context, er *session.EntRepository, itemID, itemTitle string) {
	applied, err := er.MarkStuck(ctx, itemID, domain.StuckReasonPRReadyUnmerged, domain.BacklogStatusPRPending,
		"PR is green, mergeable, and unmerged")
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markPRReadyUnmerged MarkStuck item=%s: %v", itemID, err)
		return
	}
	if !applied {
		return
	}
	rows, findErr := er.FindOpenStuckStates(ctx)
	if findErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markPRReadyUnmerged FindOpenStuckStates item=%s: %v", itemID, findErr)
		return
	}
	row, ok := backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonPRReadyUnmerged)
	if !ok || row.NotifiedAt != nil || !stuck.PRReady(row.FirstDetectedAt, time.Now()) {
		return
	}
	log.InfoLog().Printf("[BacklogLifecycle] item %s PR #%d ready to merge (unmerged past threshold)", itemID, row.PrNumber)
	l.notify(itemID,
		"PR ready to merge",
		fmt.Sprintf("%s — PR #%d is green, mergeable, and has been ready to merge for over %s. Merge it on GitHub.", itemTitle, row.PrNumber, stuck.PRReadyThreshold),
		8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		true, true, // urgent, important — green and mergeable but sitting past the ready threshold; a real, actionable nudge
	)
	if _, notifyErr := er.MarkStuckNotified(ctx, itemID, domain.StuckReasonPRReadyUnmerged); notifyErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] markPRReadyUnmerged MarkStuckNotified item=%s: %v", itemID, notifyErr)
	}
}

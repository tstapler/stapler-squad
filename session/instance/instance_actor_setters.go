package instance

// instance_actor_setters.go holds the actor-routed setters that need runtime state: tagging,
// persistence, the process, the pi session or a status transition. Setters that touch only the
// session's data are methods of internal/record (see its setters.go for the lock discipline).
//
// Every function here follows the xxxLocked / public-wrapper pattern:
//   - xxxLocked(s *instanceState, ...) runs inside an actor command; writes fields directly and
//     publishes the snapshot in the same lock section.
//   - The public method on *Instance routes through sendSyncErr so all writes are serialised by
//     the actor goroutine and never race with BuildSnapshot.

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// ---- MCPServerURL ----------------------------------------------------------------

// SetMCPServerURLProvider registers a callback buildClaudeCommand calls to
// re-resolve the MCP server URL fresh on every claude launch. Deliberately
// NOT actor-routed like SetMCPServerURL: buildClaudeCommand runs
// inside the actor's own goroutine, so an actor-routed setter would deadlock
// on the mailbox if called re-entrantly from there.
func (i *Instance) SetMCPServerURLProvider(fn func() string) {
	i.mcpServerURLProvider.Store(&fn)
}

// ---- GitHubPRURL + GitHubPRNumber -----------------------------------------------

// SetGitHubPR atomically sets the GitHub PR URL and PR number discovered after a
// RunOneShot or PR-discovery poll.  Pass prNumber=0 if not yet known.
//
// With a resolved owner/repo and a uuid the PR joins the session's PR set through
// AttachPR; otherwise only the legacy scalars are written and no link is created.
func (i *Instance) SetGitHubPR(prURL string, prNumber int) {
	i.setLegacyPR(prURL, prNumber, domain.AttachSourcePRCreationService)
}

// setLegacyPR attaches the PR with source, or writes the legacy scalars alone when
// the session cannot hold a link.
func (i *Instance) setLegacyPR(prURL string, prNumber int, source domain.AttachSource) {
	if i.attachLegacyPR(prNumber, source, domain.PRInitial{URL: prURL}) {
		return
	}
	record.StoreGitHubPRScalars(&i.rec, prURL, prNumber)
}

// SetGitHubPRNumber updates the PR number found by branch discovery. Like SetGitHubPR it
// attaches through AttachPR when the session can hold a link, and writes only the scalar when it
// cannot.
func (i *Instance) SetGitHubPRNumber(n int) {
	if i.attachLegacyPR(n, domain.AttachSourceBranchDiscovery, domain.PRInitial{}) {
		return
	}
	record.StoreGitHubPRNumber(&i.rec, n)
}

// ---- ArchivedAt -----------------------------------------------------------------

// SetArchivedAt sets or clears the ArchivedAt timestamp atomically.
// Pass nil to clear (unarchive).
func (i *Instance) SetArchivedAt(t *time.Time) {
	_ = i.sendSyncErr(func(s *instanceState) error {
		record.SetArchivedAtLocked(&s.inst.rec, t)
		if t != nil {
			stopPiOnArchive(s)
		}
		return nil
	})
}

// SetArchivedAtIfNil sets ArchivedAt to t only if it is currently nil.
// Returns true if the value was set (CAS semantics).  Now actor-routed.
// Blocks indefinitely on a busy actor — callers on a request goroutine should
// use SetArchivedAtIfNilCtx instead.
func (i *Instance) SetArchivedAtIfNil(t time.Time) bool {
	set, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		return archiveIfNilStoppingPi(s, t), nil
	})
	return set
}

// SetArchivedAtIfNilCtx is SetArchivedAtIfNil bounded by ctx: sendSyncErr has no
// deadline, so one instance mid-Start would otherwise stall a whole RPC loop.
// Returns whether the value was set, and ctx's error if the deadline fired
// before the actor ran the command. A command already on the mailbox still runs
// afterwards; that is harmless because the write is an idempotent CAS.
func (i *Instance) SetArchivedAtIfNilCtx(ctx context.Context, t time.Time) (bool, error) {
	return sendCtxValue(ctx, i, func(s *instanceState) (bool, error) {
		return archiveIfNilStoppingPi(s, t), nil
	})
}

// SetArchivedAtIfNilWhenCtx is SetArchivedAtIfNilCtx with an eligibility test that runs inside the
// actor command, after every earlier command (a retry, resume or recovery) has finished, so a
// status read taken before the call cannot go stale between the check and the write.
func (i *Instance) SetArchivedAtIfNilWhenCtx(ctx context.Context, t time.Time, eligible func(*Instance) bool) (bool, error) {
	return sendCtxValue(ctx, i, func(s *instanceState) (bool, error) {
		if !eligible(s.inst) {
			return false, nil
		}
		return record.ArchiveAtIfNilLocked(&s.inst.rec, t), nil
	})
}

// stopIfNotStoppedLocked transitions the instance to Stopped from within an
// actor command, unless it is already Stopped (Stopped→Stopped is not a
// defined transition edge, so calling transitionToLocked unconditionally
// would return ErrInvalidTransition for an already-archived-and-stopped
// session on a repeat sweep).
func stopIfNotStoppedLocked(s *instanceState, ctx context.Context) error {
	if s.inst.liveStatus() == domain.Stopped {
		return nil
	}
	return transitionToLocked(s, ctx, domain.Stopped)
}

// ArchiveWithStop sets ArchivedAt and transitions the instance to Stopped, in a
// single actor command. ArchiveSession previously only set ArchivedAt, which let
// a session sit with ArchivedAt set but Status still Active/Paused/Hibernated —
// archiving is meant to mean "this session is done," so the two must move together.
func (i *Instance) ArchiveWithStop(t time.Time) error {
	return i.sendSyncErr(func(s *instanceState) error {
		record.SetArchivedAtLocked(&s.inst.rec, &t)
		stopPiOnArchive(s)
		return stopIfNotStoppedLocked(s, context.Background())
	})
}

// SetArchivedAtIfNilAndStop is the CAS counterpart of ArchiveWithStop, used by
// ArchiveSessionByUUID (which must be safe to call unconditionally from a sweep).
// Returns true if ArchivedAt was set by this call (i.e. it was previously nil).
// No-ops the status transition if already Stopped.
func (i *Instance) SetArchivedAtIfNilAndStop(t time.Time) bool {
	set, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		if !archiveIfNilStoppingPi(s, t) {
			return false, nil
		}
		return true, stopIfNotStoppedLocked(s, context.Background())
	})
	return set
}

// ---- Program --------------------------------------------------------------------

func setProgramLocked(s *instanceState, program string) {
	s.inst.mu().Lock()
	s.inst.Program = program
	// Web clients drop an update whose UpdatedAt is unchanged.
	s.inst.UpdatedAt = time.Now()
	reclassifyTagsLocked(s, s.inst.taggingEngine)
	snap := BuildSnapshot(s.inst)
	s.inst.snapshot().Store(snap)
	s.inst.mu().Unlock()
}

// SetProgram atomically updates the Program field during program-switch.
func (i *Instance) SetProgram(program string) {
	_ = i.sendSyncErr(func(s *instanceState) error {
		setProgramLocked(s, program)
		return nil
	})
}

// ---- InitialPromptSentAt ---------------------------------------------------------

// SetInitialPromptSentAt records when InitialPrompt was actually typed into the
// tmux pane, updates the in-memory field/snapshot, and persists it (best-effort,
// non-fatal on error, same convention as the shell repository -- see session/shells) via
// the injected initialPromptRepo so a later service restart's driver goroutine
// can trust it instead of re-deriving via fragile output/JSONL heuristics.
func (i *Instance) SetInitialPromptSentAt(t time.Time) {
	record.StoreInitialPromptSentAt(&i.rec, t)
	if i.initialPromptRepo != nil {
		if err := i.initialPromptRepo.UpdateInitialPromptSentAt(context.Background(), i.Title, t); err != nil {
			log.Warn("SetInitialPromptSentAt: failed to persist", "session", i.Title, "err", err)
		}
	}
}

// ---- Title (direct/rollback path) -----------------------------------------------

func setTitleDirectLocked(s *instanceState, title string) {
	s.inst.mu().Lock()
	s.inst.pinTmuxTitleLocked()
	oldTitle := s.inst.Title
	s.inst.Title = title
	reclassifyTagsLocked(s, s.inst.taggingEngine)
	snap := BuildSnapshot(s.inst)
	s.inst.snapshot().Store(snap)
	s.inst.mu().Unlock()
	s.inst.syncProcessLabel(title)
	s.inst.piState.Rekey(piHost{s.inst})
	s.inst.controllerManager.Retitle(oldTitle, title)
}

// SetTitleDirect sets the Title field directly without tmux-session constraints.
// Use only from RPC handlers that have already validated uniqueness and title
// constraints (e.g. UpdateSession, RenameSession rollback).
func (i *Instance) SetTitleDirect(title string) {
	_ = i.sendSyncErr(func(s *instanceState) error {
		setTitleDirectLocked(s, title)
		return nil
	})
}

// ---- AutoApprove ------------------------------------------------------------------

// SetAutoApprove sets the AutoApprove flag and, if the session is currently Active,
// restarts it so the flag takes effect immediately (the flag is baked into the launch
// command at spawn time, like Program -- not re-checked live, unlike AutonomousMode).
// persist is called before the restart so a crash between setting and restarting doesn't
// lose the change; the field mutation and persist survive even if the subsequent restart
// fails (matching SwitchProgram's documented ordering).
//
// The full set->persist->restart sequence runs under restartTriggerMu, the same lock
// SwitchProgram holds for its own restart sequence, so a program switch and an
// auto-approve toggle firing near-simultaneously on the same instance serialize instead
// of both observing Status == Active and double-restarting the tmux session.
func (i *Instance) SetAutoApprove(v bool, persist func() error) error {
	i.restartTriggerMu.Lock()
	defer i.restartTriggerMu.Unlock()

	if err := record.StoreAutoApprove(&i.rec, v); err != nil {
		return err
	}
	if persist != nil {
		if err := persist(); err != nil {
			return err
		}
	}
	if i.liveStatus() == domain.Active {
		return i.Restart(true, "")
	}
	return nil
}

// ---- GitHubResolution -------------------------------------------------------------

func setGitHubResolutionLocked(s *instanceState, r domain.GitHubResolution) {
	s.inst.mu().Lock()
	s.inst.Path = r.Path
	if r.Branch != "" {
		s.inst.Branch = r.Branch
	}
	s.inst.GitHubOwner = r.Owner
	s.inst.GitHubRepo = r.Repo
	s.inst.GitHubSourceRef = r.SourceRef
	s.inst.ClonedRepoPath = r.ClonedRepoPath
	s.inst.touchUpdatedAt()
	reclassifyTagsLocked(s, s.inst.taggingEngine)
	snap := BuildSnapshot(s.inst)
	s.inst.snapshot().Store(snap)
	s.inst.mu().Unlock()
}

// SetGitHubResolution patches Path/Branch/GitHub* metadata onto an instance
// once a deferred GitHub URL resolution (Epic 2.1) completes in the
// background, ahead of Start(). Actor-routed like every other field setter in
// this file — callers must not write these fields directly.
func (i *Instance) SetGitHubResolution(r domain.GitHubResolution) {
	_ = i.sendSyncErr(func(s *instanceState) error {
		setGitHubResolutionLocked(s, r)
		return nil
	})
	// After the owner/repo above are published: the PR the URL named joins the set.
	if r.PRNumber > 0 {
		i.setLegacyPR(r.PRURL, r.PRNumber, domain.AttachSourceCreatedFromURL)
	}
}

// applyWorktreeDetectionLocked writes DetectAndPopulateWorktreeInfo's
// detected worktree/GitHub fields under i.mu, mirroring
// setGitHubResolutionLocked -- closes their write/write race.
func applyWorktreeDetectionLocked(s *instanceState, info *repopath.WorktreeInfo) {
	s.inst.mu().Lock()
	s.inst.IsWorktree = info.IsWorktree
	if info.IsWorktree && info.MainRepoRoot != "" {
		s.inst.MainRepoPath = info.MainRepoRoot
	}
	if s.inst.GitHubOwner == "" && info.GitHubOwner != "" {
		s.inst.GitHubOwner = info.GitHubOwner
	}
	if s.inst.GitHubRepo == "" && info.GitHubRepo != "" {
		s.inst.GitHubRepo = info.GitHubRepo
	}
	if s.inst.GitHubHost == "" && info.GitHubHost != "" {
		s.inst.GitHubHost = info.GitHubHost
	}
	snap := BuildSnapshot(s.inst)
	s.inst.snapshot().Store(snap)
	s.inst.mu().Unlock()
}

// ---- Session tagging fixpoint hook (session-classifier-pipeline Epic 3.3) --------

// sessionTaggingContextFromState builds a classifier.SessionTaggingContext from the
// in-progress instanceState. Tags is defensively copied since ApplyToFixpoint/EvalOnce
// only ever read it, but callers of this function must not alias s.inst.Tags into a
// context that outlives the current critical section.
func sessionTaggingContextFromState(s *instanceState) classifier.SessionTaggingContext {
	return classifier.SessionTaggingContext{
		Name:    s.inst.Title,
		Branch:  s.inst.Branch,
		Path:    s.inst.Path,
		Program: s.inst.Program,
		Tags:    append([]string(nil), s.inst.Tags...),
	}
}

// reclassifyTagsLocked runs one fixpoint tagging pass against s's current field values and
// merges the result into s.inst.Tags/RuleTagProvenance, retracting any rule-owned tag whose
// condition no longer holds. Must be called with s.inst.mu already held by the caller (the
// xxxLocked convention) — every actor setter that mutates Name/Branch/Path/Program calls this
// before its own buildSnapshot, so tag changes land in the same published snapshot as the
// field change that triggered them. engine may be nil (tagging not wired for this Instance,
// e.g. bare struct-literal tests) — a no-op in that case.
func reclassifyTagsLocked(s *instanceState, engine *classifier.TaggingEngine) {
	if engine == nil {
		return
	}
	ctx := sessionTaggingContextFromState(s)
	matches, capHit, stillChurning := engine.ApplyToFixpoint(ctx)
	if capHit {
		log.Warn("tagging fixpoint hit iteration cap without converging", "session", s.inst.Title, "still_churning", stillChurning)
	}
	recordTagFires(s.inst, matches)
	state := s.inst.tagState()
	state.ApplyMatches(matches)
	// Re-read Tags after ApplyMatches so RequiredTags-dependent rules are checked
	// against the post-apply tag set, not the pre-fixpoint snapshot captured above.
	ctx.Tags = s.inst.Tags
	state.RetractStale(engine.Rules(), ctx, s.inst.Title)
	state.DropUnclassified()
}

// recordTagFires notifies i.tagFireRecorder (if any) of every rule that matched this pass,
// independent of whether the resulting tag survives suppression filtering (Task 2.3.3c) —
// "the rule fired" is a fact about its condition matching, not about the tag's final state.
func recordTagFires(i *Instance, matches []classifier.TagMatch) {
	if i.tagFireRecorder == nil {
		return
	}
	for _, m := range matches {
		i.tagFireRecorder.RecordTaggingRuleFire(m.RuleID)
	}
}

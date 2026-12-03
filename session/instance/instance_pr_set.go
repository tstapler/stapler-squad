package instance

import (
	"errors"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/prset"
)

// instance_pr_set.go holds the actor setters for a session's linked pull
// requests. Each one follows the setGitHubPRURLLocked protocol (lock, mutate,
// buildSnapshot, unlock, Store) and changes the in-memory set only. Storage is
// a separate step: AttachPR persists afterwards through prSetPersister, reading
// the values from Snapshot() at persist time. State columns are never written
// from here (invariant I1); ApplyPRUpdate and MarkPRTerminal only mirror an
// observation the poller already wrote to the state row.

// AttachPR upserts ref into the session's PR set. It is idempotent per ref, takes
// the role from AssignRole, and returns ErrNoSessionUUID (changing nothing) for a
// session without a uuid so the caller can use the legacy scalar path. The
// database write follows the actor call; a failure or a not-yet-persisted session
// row only marks the set pending for the next full save.
func (i *Instance) AttachPR(ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial) error {
	if ref.IsZero() {
		return prset.ErrZeroPRRef
	}
	out, err := sendSyncValue(i, func(s *instanceState) (attachOutcome, error) {
		view, added, err := attachPRLocked(s.inst, ref, source, initial)
		return attachOutcome{view: view, added: added}, err
	})
	if err != nil || !out.added {
		return err
	}
	i.PRTracker().PersistAttach(out.view)
	log.Info("session pr attached", "session", i.Snapshot().Title, "pr", ref.String(), "role", out.view.Role, "source", source)
	return nil
}

type attachOutcome struct {
	view  domain.PRView
	added bool
}

func attachPRLocked(inst *Instance, ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial) (domain.PRView, bool, error) {
	inst.mu().Lock()
	now := time.Now() // taken under the lock so AttachedAt order matches slice order
	if inst.UUID == "" {
		inst.mu().Unlock()
		return domain.PRView{}, false, domain.ErrNoSessionUUID
	}
	if existing, ok := prset.FindPR(inst.PRs, ref); ok {
		inst.mu().Unlock()
		return existing, false, nil
	}
	if len(inst.PRs) >= domain.MaxSessionPRLinks {
		inst.mu().Unlock()
		return domain.PRView{}, false, domain.ErrSessionPRLinkCap
	}
	before := activePRNumber(inst)
	view := domain.PRView{
		Ref: ref, State: initial.StateOrUnknown(), StoredTerminal: initial.Terminal, URL: initial.URL, Title: initial.Title,
		HeadBranch: initial.HeadBranch, BaseBranch: initial.BaseBranch, IsDraft: initial.IsDraft,
		SessionUUID: inst.UUID, Role: domain.AssignRole(inst.PRs, initial.BaseBranch),
		AttachSource: source, AttachedAt: now,
	}
	inst.PRs = append(inst.PRs, view)
	inst.HasPRLinks = true
	prset.ObserveSessionPRCount(len(inst.PRs))
	if inst.LegacyPRUnrepresented && inst.GitHubPRNumber == ref.Number() {
		inst.LegacyPRUnrepresented = false
	}
	publishPRSetLocked(inst, before)
	return view, true, nil
}

// ApplyPRUpdate overwrites ref's in-memory status with a poller observation (the
// existing PRStatusUpdate; an unparseable State leaves the state unchanged) and
// reports whether ref is in the set.
func (i *Instance) ApplyPRUpdate(ref domain.PRRef, u PRStatusUpdate) bool {
	return i.mutatePR(ref, func(v *domain.PRView) { applyUpdateToView(v, u) })
}

// MirrorPRPollFacts copies the poll bookkeeping and title of a fresh state row
// onto the live view, so the session's PR list reports verify attempts and the
// title without waiting for a reload. Zero fields in fresh clear the view's.
func (i *Instance) MirrorPRPollFacts(ref domain.PRRef, fresh domain.PRView) bool {
	return i.mutatePR(ref, func(v *domain.PRView) {
		if fresh.Title != "" {
			v.Title = fresh.Title
		}
		v.PollFailCount, v.FirstFailAt, v.PollError = fresh.PollFailCount, fresh.FirstFailAt, fresh.PollError
		v.LastPolledAt, v.RateLimitResetAt = fresh.LastPolledAt, fresh.RateLimitResetAt
	})
}

func applyUpdateToView(v *domain.PRView, u PRStatusUpdate) {
	if st, err := domain.ParsePRState(u.State); err == nil {
		v.State = st
	}
	v.StoredTerminal, v.IsDraft = u.Terminal, u.IsDraft
	v.CheckConclusion, v.ApprovedCount, v.ChangesRequestedCount = u.CheckConclusion, u.ApprovedCount, u.ChangesReqCount
	v.LastCheckedAt = time.Now()
}

// applyLegacyUpdateToActivePR carries a legacy per-session observation onto the
// active PR's view, so the snapshot's active-PR projection keeps it (with every
// scope off the legacy loop is the only thing that updates a session's PRs).
// The caller holds inst.mu.
func applyLegacyUpdateToActivePR(inst *Instance, u PRStatusUpdate) {
	if active := domain.ActivePR(inst.PRs, inst.Branch); active != nil {
		if idx := prset.IndexOfPR(inst.PRs, active.Ref); idx >= 0 {
			applyUpdateToView(&inst.PRs[idx], u)
		}
	}
}

// MarkPRTerminal records that ref reached a closed or merged state.
func (i *Instance) MarkPRTerminal(ref domain.PRRef, state domain.PRState) bool {
	if !state.Terminal() {
		return false
	}
	return i.mutatePR(ref, func(v *domain.PRView) { v.State, v.StoredTerminal = state, true })
}

// PinPR pins ref as the session's active PR (clearing every other pin) or unpins it.
func (i *Instance) PinPR(ref domain.PRRef, pinned bool) bool {
	found, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		inst := s.inst
		inst.mu().Lock()
		if prset.IndexOfPR(inst.PRs, ref) < 0 {
			inst.mu().Unlock()
			return false, nil
		}
		before := activePRNumber(inst)
		for idx := range inst.PRs {
			inst.PRs[idx].Pinned = pinned && inst.PRs[idx].Ref == ref
		}
		publishPRSetLocked(inst, before)
		return true, nil
	})
	return found
}

// DetachPR removes ref from the in-memory set and reports whether it was there.
// A detach of the unrepresented legacy number clears LegacyPRUnrepresented: the
// caller's tombstone now covers it.
func (i *Instance) DetachPR(ref domain.PRRef) bool {
	found, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		return detachPRLocked(s.inst, ref), nil
	})
	return found
}

func detachPRLocked(inst *Instance, ref domain.PRRef) bool {
	inst.mu().Lock()
	idx := prset.IndexOfPR(inst.PRs, ref)
	if idx < 0 {
		inst.mu().Unlock()
		return false
	}
	before := activePRNumber(inst)
	inst.PRs = append(append([]domain.PRView(nil), inst.PRs[:idx]...), inst.PRs[idx+1:]...)
	inst.HasPRLinks = len(inst.PRs) > 0
	if inst.LegacyPRUnrepresented && inst.GitHubPRNumber == ref.Number() {
		inst.LegacyPRUnrepresented = false
	}
	if len(inst.PRs) == 0 && !inst.LegacyPRUnrepresented {
		// Removing the last link leaves nothing to project; PersistPRMirror clears the row the same way.
		inst.GitHubPRNumber, inst.GitHubPRURL, inst.GitHubPRStatusTerminal = 0, "", false
	}
	publishPRSetLocked(inst, before)
	return true
}

func (i *Instance) mutatePR(ref domain.PRRef, mutate func(*domain.PRView)) bool {
	found, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		inst := s.inst
		inst.mu().Lock()
		idx := prset.IndexOfPR(inst.PRs, ref)
		if idx < 0 {
			inst.mu().Unlock()
			return false, nil
		}
		before := activePRNumber(inst)
		mutate(&inst.PRs[idx])
		publishPRSetLocked(inst, before)
		return true, nil
	})
	return found
}

// publishPRSetLocked mirrors the projection into the raw legacy fields, logs an
// active-PR change, then unlocks and publishes the snapshot. The caller holds inst.mu.
func publishPRSetLocked(inst *Instance, before int) {
	if m, ok := domain.ProjectLegacyPRMirror(inst.PRs, inst.Branch); ok {
		inst.GitHubPRNumber, inst.GitHubPRURL, inst.GitHubPRStatusTerminal = m.Number, m.URL, m.Terminal
	}
	after, title := inst.GitHubPRNumber, inst.Title
	snap := BuildSnapshot(inst)
	inst.snapshot().Store(snap)
	inst.mu().Unlock()
	if after != before {
		log.Info("session active pr changed", "session", title, "from", before, "to", after)
	}
}

// activePRNumber is the number the legacy scalars show now. The caller holds inst.mu.
func activePRNumber(inst *Instance) int {
	if m, ok := domain.ProjectLegacyPRMirror(inst.PRs, inst.Branch); ok {
		return m.Number
	}
	return inst.GitHubPRNumber
}

// attachLegacyPR routes a legacy scalar write through AttachPR and reports
// whether it did. It declines (false) when there is no number, no resolved
// owner/repo, or no uuid, so the caller writes the scalar alone.
func (i *Instance) attachLegacyPR(number int, source domain.AttachSource, initial domain.PRInitial) bool {
	if number <= 0 {
		return false
	}
	g := i.Snapshot().GitHub
	ref, err := domain.NewPRRef(g.GitHubHost, g.GitHubOwner, g.GitHubRepo, number)
	if err != nil {
		return false
	}
	switch err := i.AttachPR(ref, source, initial); {
	case err == nil:
		return true
	case errors.Is(err, domain.ErrNoSessionUUID):
		if i.prLegacyPathLogged.CompareAndSwap(false, true) {
			log.Info("session has no uuid; writing the legacy PR scalar only", "session", i.Snapshot().Title)
		}
		return false
	default:
		log.Warn("attach PR failed; writing the legacy PR scalar only", "session", i.Snapshot().Title, "err", err)
		return false
	}
}

// AttachScannedPR links a PR the terminal scan found in push or `gh pr create`
// output. The caller has already matched the URL's host, owner and repo to the
// session's. A session that cannot hold a link (no uuid) takes the legacy scalar
// write instead, clearing the stored terminal flag when the number changes so a
// merged PR's true does not ride onto the new one.
func (i *Instance) AttachScannedPR(prURL string, number int) {
	if i.attachLegacyPR(number, domain.AttachSourcePushScan, domain.PRInitial{URL: prURL}) {
		return
	}
	changed, _ := sendSyncValue(i, func(s *instanceState) (bool, error) {
		inst := s.inst
		inst.mu().Lock()
		changed := inst.GitHubPRNumber != number
		inst.GitHubPRURL, inst.GitHubPRNumber = prURL, number
		if changed {
			inst.GitHubPRStatusTerminal = false
		}
		snap := BuildSnapshot(inst)
		inst.snapshot().Store(snap)
		inst.mu().Unlock()
		return changed, nil
	})
	if changed {
		i.PRTracker().PersistTerminalClear()
	}
}

// ReconcilePRMirror makes the legacy scalars equal the ActivePR projection. The
// in-memory fields are fixed through the actor, silently; the outcome is drift
// only when the stored columns (stored, nil when unknown) differ from the
// projection, or, without a stored value, when the in-memory fields did. A session
// whose legacy number is unrepresented and untombstoned is left alone (counted by
// the caller). A stored URL that is merely empty is not drift.
func (i *Instance) ReconcilePRMirror(stored *prset.PRMirror, p prset.PrMirrorPersister) prset.MirrorOutcome {
	out, _ := sendSyncValue(i, func(s *instanceState) (prset.MirrorOutcome, error) {
		return reconcilePRMirrorLocked(s.inst, stored), nil
	})
	if out == prset.MirrorCorrected {
		i.PRTracker().PersistMirrorFromSnapshot(p)
	}
	return out
}

func reconcilePRMirrorLocked(inst *Instance, stored *prset.PRMirror) prset.MirrorOutcome {
	inst.mu().Lock()
	if inst.LegacyPRUnrepresented && inst.GitHubPRNumber > 0 {
		inst.mu().Unlock()
		return prset.MirrorUnrepresentedSkipped
	}
	m, ok := domain.ProjectLegacyPRMirror(inst.PRs, inst.Branch)
	if !ok {
		inst.mu().Unlock()
		return prset.MirrorInSync
	}
	want := prset.PRMirror{URL: m.URL, Number: m.Number, Terminal: m.Terminal}
	rawDrift := (prset.PRMirror{URL: inst.GitHubPRURL, Number: inst.GitHubPRNumber, Terminal: inst.GitHubPRStatusTerminal}) != want
	drift := rawDrift
	if stored != nil {
		drift = prset.MirrorDiffers(*stored, want)
	}
	if rawDrift {
		publishPRSetLocked(inst, inst.GitHubPRNumber)
	} else {
		inst.mu().Unlock()
	}
	if drift {
		return prset.MirrorCorrected
	}
	return prset.MirrorInSync
}

package record

// prs.go holds the in-memory writers of a session's linked pull requests and their legacy scalar
// projection. Each one locks, mutates, builds and stores the snapshot, then unlocks. Storage is a
// separate step in Instance. State columns are never written from here (invariant I1);
// UpdatePRStatus and the view mutators only mirror an observation the poller already made.

import (
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// PRHooks are the side effects the PR writers report to Instance, which can reach logging and
// metrics. Both fields are required.
type PRHooks struct {
	// LinkAdded receives the new link count; it runs under the instance lock.
	LinkAdded func(count int)
	// ActiveChanged reports a change of the active PR number; it runs after the lock is released.
	ActiveChanged func(title string, from, to int)
}

// AttachPRLocked upserts ref into the PR set, idempotently per ref, taking the role from
// AssignRole, and reports whether it added a link. It must run inside an actor command.
func AttachPRLocked(r *Record, ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial, h PRHooks) (domain.PRView, bool, error) {
	r.core.mu.Lock()
	now := time.Now() // taken under the lock so AttachedAt order matches slice order
	if r.UUID == "" {
		r.core.mu.Unlock()
		return domain.PRView{}, false, domain.ErrNoSessionUUID
	}
	if existing, ok := domain.FindPR(r.PRs, ref); ok {
		r.core.mu.Unlock()
		return existing, false, nil
	}
	if len(r.PRs) >= domain.MaxSessionPRLinks {
		r.core.mu.Unlock()
		return domain.PRView{}, false, domain.ErrSessionPRLinkCap
	}
	before := r.activePRNumber()
	view := domain.PRView{
		Ref: ref, State: initial.StateOrUnknown(), StoredTerminal: initial.Terminal, URL: initial.URL, Title: initial.Title,
		HeadBranch: initial.HeadBranch, BaseBranch: initial.BaseBranch, IsDraft: initial.IsDraft,
		SessionUUID: r.UUID, Role: domain.AssignRole(r.PRs, initial.BaseBranch),
		AttachSource: source, AttachedAt: now,
	}
	r.PRs = append(r.PRs, view)
	r.HasPRLinks = true
	h.LinkAdded(len(r.PRs))
	if r.LegacyPRUnrepresented && r.GitHubPRNumber == ref.Number() {
		r.LegacyPRUnrepresented = false
	}
	r.publishPRSetAndUnlock(before, h)
	return view, true, nil
}

// MutatePR applies mutate to ref's view on the actor and reports whether ref is in the set.
func MutatePR(r *Record, ref domain.PRRef, h PRHooks, mutate func(*domain.PRView)) bool {
	return ask(r, func(r *Record) bool {
		r.core.mu.Lock()
		idx := domain.IndexOfPR(r.PRs, ref)
		if idx < 0 {
			r.core.mu.Unlock()
			return false
		}
		before := r.activePRNumber()
		mutate(&r.PRs[idx])
		r.publishPRSetAndUnlock(before, h)
		return true
	})
}

// PinPR pins ref as the session's active PR (clearing every other pin) or unpins it.
func PinPR(r *Record, ref domain.PRRef, pinned bool, h PRHooks) bool {
	return ask(r, func(r *Record) bool {
		r.core.mu.Lock()
		if domain.IndexOfPR(r.PRs, ref) < 0 {
			r.core.mu.Unlock()
			return false
		}
		before := r.activePRNumber()
		for idx := range r.PRs {
			r.PRs[idx].Pinned = pinned && r.PRs[idx].Ref == ref
		}
		r.publishPRSetAndUnlock(before, h)
		return true
	})
}

// DetachPR removes ref from the in-memory set on the actor and reports whether it was there.
// A detach of the unrepresented legacy number clears LegacyPRUnrepresented: the
// caller's tombstone now covers it.
func DetachPR(r *Record, ref domain.PRRef, h PRHooks) bool {
	return ask(r, func(r *Record) bool {
		r.core.mu.Lock()
		idx := domain.IndexOfPR(r.PRs, ref)
		if idx < 0 {
			r.core.mu.Unlock()
			return false
		}
		before := r.activePRNumber()
		r.PRs = append(append([]domain.PRView(nil), r.PRs[:idx]...), r.PRs[idx+1:]...)
		r.HasPRLinks = len(r.PRs) > 0
		if r.LegacyPRUnrepresented && r.GitHubPRNumber == ref.Number() {
			r.LegacyPRUnrepresented = false
		}
		if len(r.PRs) == 0 && !r.LegacyPRUnrepresented {
			// Removing the last link leaves nothing to project; PersistPRMirror clears the row the same way.
			r.GitHubPRNumber, r.GitHubPRURL, r.GitHubPRStatusTerminal = 0, "", false
		}
		r.publishPRSetAndUnlock(before, h)
		return true
	})
}

// publishPRSetAndUnlock mirrors the projection into the raw legacy fields, publishes the
// snapshot, releases the instance lock (which the caller holds) and reports an active-PR change.
func (r *Record) publishPRSetAndUnlock(before int, h PRHooks) {
	if m, ok := domain.ProjectLegacyPRMirror(r.PRs, r.Branch); ok {
		r.GitHubPRNumber, r.GitHubPRURL, r.GitHubPRStatusTerminal = m.Number, m.URL, m.Terminal
	}
	after, title := r.GitHubPRNumber, r.Title
	r.core.snapshot.Store(BuildSnapshot(r))
	r.core.mu.Unlock()
	if after != before {
		h.ActiveChanged(title, before, after)
	}
}

// activePRNumber is the number the legacy scalars show now. The caller holds the instance lock.
func (r *Record) activePRNumber() int {
	if m, ok := domain.ProjectLegacyPRMirror(r.PRs, r.Branch); ok {
		return m.Number
	}
	return r.GitHubPRNumber
}

// StoreScannedPR writes a scanned PR's legacy scalars alone, clearing the stored terminal flag
// when the number changes so a merged PR's true does not ride onto the new one, and reports
// whether the number changed.
func StoreScannedPR(r *Record, prURL string, number int) bool {
	return ask(r, func(r *Record) bool {
		var changed bool
		r.locked(func(r *Record) {
			changed = r.GitHubPRNumber != number
			r.GitHubPRURL, r.GitHubPRNumber = prURL, number
			if changed {
				r.GitHubPRStatusTerminal = false
			}
		})
		return changed
	})
}

// ReconcilePRMirror makes the legacy scalars equal the ActivePR projection, silently, through the
// actor. A session whose legacy number is unrepresented and untombstoned is left alone (skipped).
// drift reports whether storedDiffers rejects the projection or, with a nil storedDiffers (stored
// value unknown), whether the in-memory fields differed. storedDiffers runs under the lock.
func ReconcilePRMirror(r *Record, storedDiffers func(want domain.LegacyPRMirror) bool, h PRHooks) (skipped, drift bool) {
	type outcome struct{ skipped, drift bool }
	out := ask(r, func(r *Record) outcome {
		r.core.mu.Lock()
		if r.LegacyPRUnrepresented && r.GitHubPRNumber > 0 {
			r.core.mu.Unlock()
			return outcome{skipped: true}
		}
		want, ok := domain.ProjectLegacyPRMirror(r.PRs, r.Branch)
		if !ok {
			r.core.mu.Unlock()
			return outcome{}
		}
		rawDrift := (domain.LegacyPRMirror{Number: r.GitHubPRNumber, URL: r.GitHubPRURL, Terminal: r.GitHubPRStatusTerminal}) != want
		drift := rawDrift
		if storedDiffers != nil {
			drift = storedDiffers(want)
		}
		if rawDrift {
			r.publishPRSetAndUnlock(r.GitHubPRNumber, h)
		} else {
			r.core.mu.Unlock()
		}
		return outcome{drift: drift}
	})
	return out.skipped, out.drift
}

// UpdatePRStatus atomically updates the PR status fields on this instance.
// Called by PRStatusPoller on each successful fetch.
// The result reports whether the priority or check conclusion changed.
func (r *Record) UpdatePRStatus(update domain.PRStatusUpdate) domain.PRUpdateResult {
	return ask(r, func(r *Record) domain.PRUpdateResult {
		var result domain.PRUpdateResult
		// The lock guards the writes and the snapshot build together: legacy writers mutate other
		// fields directly under it from outside the actor (see Attach).
		r.core.mu.Lock()
		result.PriorityChanged = update.Priority != r.GitHubPRPriority
		result.CheckConclusionChanged = update.CheckConclusion != r.GitHubCheckConclusion
		r.GitHubPRState = update.State
		r.GitHubPRPriority = update.Priority
		r.GitHubPRIsDraft = update.IsDraft
		r.GitHubApprovedCount = update.ApprovedCount
		r.GitHubChangesReqCount = update.ChangesReqCount
		r.GitHubCheckConclusion = update.CheckConclusion
		r.GitHubPRStatusTerminal = update.Terminal
		r.GitHubChecks = update.Checks
		r.GitHubReviewFeedback = update.Reviews
		r.GitHubMergeable = update.Mergeable
		r.LastPRStatusCheck = time.Now()
		update.ApplyToActive(r.PRs, r.Branch)
		snap := BuildSnapshot(r)
		r.core.mu.Unlock()
		r.core.snapshot.Store(snap)
		return result
	})
}

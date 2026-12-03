package instance

import (
	"errors"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
	"github.com/tstapler/stapler-squad/session/prset"
)

// instance_pr_set.go is Instance's side of a session's linked pull requests. The in-memory
// writers are in internal/record (prs.go); this file adds logging, metrics and the storage step:
// AttachPR persists afterwards through prset, reading the values from Snapshot() at persist time.

// prHooks reports record's PR writes to the link-count metric and the log.
var prHooks = record.PRHooks{
	LinkAdded: prset.ObserveSessionPRCount,
	ActiveChanged: func(title string, from, to int) {
		log.Info("session active pr changed", "session", title, "from", from, "to", to)
	},
}

// AttachPR upserts ref into the session's PR set. It is idempotent per ref, takes
// the role from AssignRole, and returns ErrNoSessionUUID (changing nothing) for a
// session without a uuid so the caller can use the legacy scalar path. The
// database write follows the actor call; a failure or a not-yet-persisted session
// row only marks the set pending for the next full save.
func (i *Instance) AttachPR(ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial) error {
	if ref.IsZero() {
		return prset.ErrZeroPRRef
	}
	type attachOutcome struct {
		view  domain.PRView
		added bool
	}
	out, err := sendSyncValue(i, func(s *instanceState) (attachOutcome, error) {
		view, added, err := record.AttachPRLocked(&s.inst.rec, ref, source, initial, prHooks)
		return attachOutcome{view: view, added: added}, err
	})
	if err != nil || !out.added {
		return err
	}
	i.PRTracker().PersistAttach(out.view)
	log.Info("session pr attached", "session", i.Snapshot().Title, "pr", ref.String(), "role", out.view.Role, "source", source)
	return nil
}

// ApplyPRUpdate overwrites ref's in-memory status with a poller observation (an
// unparseable State leaves the state unchanged) and reports whether ref is in the set.
func (i *Instance) ApplyPRUpdate(ref domain.PRRef, u domain.PRStatusUpdate) bool {
	return record.MutatePR(&i.rec, ref, prHooks, func(v *domain.PRView) { u.ApplyTo(v) })
}

// MirrorPRPollFacts copies the poll bookkeeping and title of a fresh state row
// onto the live view, so the session's PR list reports verify attempts and the
// title without waiting for a reload. Zero fields in fresh clear the view's.
func (i *Instance) MirrorPRPollFacts(ref domain.PRRef, fresh domain.PRView) bool {
	return record.MutatePR(&i.rec, ref, prHooks, func(v *domain.PRView) {
		if fresh.Title != "" {
			v.Title = fresh.Title
		}
		v.PollFailCount, v.FirstFailAt, v.PollError = fresh.PollFailCount, fresh.FirstFailAt, fresh.PollError
		v.LastPolledAt, v.RateLimitResetAt = fresh.LastPolledAt, fresh.RateLimitResetAt
	})
}

// MarkPRTerminal records that ref reached a closed or merged state.
func (i *Instance) MarkPRTerminal(ref domain.PRRef, state domain.PRState) bool {
	if !state.Terminal() {
		return false
	}
	return record.MutatePR(&i.rec, ref, prHooks, func(v *domain.PRView) { v.State, v.StoredTerminal = state, true })
}

// PinPR pins ref as the session's active PR (clearing every other pin) or unpins it.
func (i *Instance) PinPR(ref domain.PRRef, pinned bool) bool {
	return record.PinPR(&i.rec, ref, pinned, prHooks)
}

// DetachPR removes ref from the in-memory set and reports whether it was there.
func (i *Instance) DetachPR(ref domain.PRRef) bool {
	return record.DetachPR(&i.rec, ref, prHooks)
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
// write instead (record.StoreScannedPR).
func (i *Instance) AttachScannedPR(prURL string, number int) {
	if i.attachLegacyPR(number, domain.AttachSourcePushScan, domain.PRInitial{URL: prURL}) {
		return
	}
	if record.StoreScannedPR(&i.rec, prURL, number) {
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
	var differs func(domain.LegacyPRMirror) bool
	if stored != nil {
		differs = func(want domain.LegacyPRMirror) bool {
			return prset.MirrorDiffers(*stored, prset.PRMirror{URL: want.URL, Number: want.Number, Terminal: want.Terminal})
		}
	}
	switch skipped, drift := record.ReconcilePRMirror(&i.rec, differs, prHooks); {
	case skipped:
		return prset.MirrorUnrepresentedSkipped
	case drift:
		i.PRTracker().PersistMirrorFromSnapshot(p)
		return prset.MirrorCorrected
	default:
		return prset.MirrorInSync
	}
}

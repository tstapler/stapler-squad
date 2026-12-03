package prset

import (
	"context"
	"errors"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// PRMirror is the legacy scalar PR columns on the session row.
type PRMirror struct {
	URL      string
	Number   int
	Terminal bool
}

// mirrorOf is the legacy scalar columns carried by g.
func mirrorOf(g domain.GitHubIntegration) PRMirror {
	return PRMirror{URL: g.GitHubPRURL, Number: g.GitHubPRNumber, Terminal: g.GitHubPRStatusTerminal}
}

// PrSetPersister is the storage seam AttachPR persists through; *Storage is the
// only implementation.
type PrSetPersister interface {
	AttachSessionPR(ctx context.Context, sessionUUID string, ref domain.PRRef, link domain.PRLink, mirror PRMirror) (domain.PRLinkResult, error)
	UpdateGitHubPRStatusTerminal(title string, terminal bool) error
	PersistPRMirror(sessionUUID, url string, number int, terminal bool) error
}

// MirrorOutcome is the result of reconciling one session's legacy PR scalars.
type MirrorOutcome int

const (
	MirrorInSync MirrorOutcome = iota
	MirrorCorrected
	MirrorUnrepresentedSkipped
)

// PrMirrorPersister is the storage seam the reconciler persists through.
type PrMirrorPersister interface {
	PersistPRMirror(sessionUUID, url string, number int, terminal bool) error
}

// MirrorDiffers reports whether the stored mirror needs correcting to want. A stored URL that is
// merely empty is not drift.
func MirrorDiffers(stored, want PRMirror) bool {
	if stored.Number != want.Number || stored.Terminal != want.Terminal {
		return true
	}
	return stored.URL != "" && stored.URL != want.URL
}

// IndexOfPR is the position of ref in prs, or -1.
func IndexOfPR(prs []domain.PRView, ref domain.PRRef) int {
	for idx := range prs {
		if prs[idx].Ref == ref {
			return idx
		}
	}
	return -1
}

// FindPR returns ref's view from prs.
func FindPR(prs []domain.PRView, ref domain.PRRef) (domain.PRView, bool) {
	if idx := IndexOfPR(prs, ref); idx >= 0 {
		return prs[idx], true
	}
	return domain.PRView{}, false
}

// PrInitialOf is the initial facts carried by v.
func PrInitialOf(v domain.PRView) domain.PRInitial {
	return domain.PRInitial{
		State: v.State, Terminal: v.StoredTerminal, URL: v.URL, Title: v.Title,
		HeadBranch: v.HeadBranch, BaseBranch: v.BaseBranch, IsDraft: v.IsDraft,
	}
}

// PersistAttach writes the new link and the mirror in one repository
// transaction. Persists of one session are serialized and read Snapshot() inside
// the lock, so a slower writer can never land an older mirror after a newer one.
// Crash-loss window: between the actor call returning and this commit the link
// exists only in memory; the next full save re-writes it (persist-pending).
func (t Tracker) PersistAttach(view domain.PRView) {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	if t.state.persister == nil {
		t.state.persistPending.Store(true)
		return
	}
	snap := t.host.Snapshot()
	link := domain.PRLink{Role: view.Role, Source: view.AttachSource, AttachedAt: view.AttachedAt, Initial: PrInitialOf(view)}
	res, err := t.state.persister.AttachSessionPR(context.Background(), snap.UUID, view.Ref, link, mirrorOf(snap.GitHub))
	switch {
	case err == nil && res.Tombstoned:
		t.host.DetachInMemory(view.Ref)
		log.Info("attach skipped: PR was detached earlier", "session", snap.Title, "pr", view.Ref.String())
		// The tombstoned attach wrote no mirror, but the detach may have changed the
		// in-memory scalars (down to zero); the stored columns must follow.
		g := t.host.Snapshot().GitHub
		if perr := t.state.persister.PersistPRMirror(snap.UUID, g.GitHubPRURL, g.GitHubPRNumber, g.GitHubPRStatusTerminal); perr != nil {
			t.state.persistPending.Store(true)
			log.Warn("persist mirror after tombstoned attach failed", "session", snap.Title, "err", perr)
		}
	case err == nil:
	case errors.Is(err, domain.ErrSessionNotPersisted):
		t.state.persistPending.Store(true)
	default:
		t.state.persistPending.Store(true)
		log.Warn("persist PR link failed; the next save retries", "session", snap.Title, "pr", view.Ref.String(), "err", err)
	}
}

// PersistTerminalClear writes terminal=false to the session row at once (title
// keyed, so it works without a uuid or a link). When that is not possible the
// terminalClearPending bit makes the next full save write it.
func (t Tracker) PersistTerminalClear() {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	if t.state.persister == nil {
		t.state.terminalClearPending.Store(true)
		return
	}
	title := t.host.Snapshot().Title
	if err := t.state.persister.UpdateGitHubPRStatusTerminal(title, false); err != nil {
		t.state.terminalClearPending.Store(true)
		log.Warn("clear stored PR terminal flag failed; the next save retries", "session", title, "err", err)
	}
}

// PersistMirrorFromSnapshot writes the snapshot's legacy scalars, serialized with
// PersistAttach so an older mirror never lands after a newer one.
func (t Tracker) PersistMirrorFromSnapshot(p PrMirrorPersister) {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	snap := t.host.Snapshot()
	if snap.UUID == "" {
		return
	}
	g := snap.GitHub
	err := p.PersistPRMirror(snap.UUID, g.GitHubPRURL, g.GitHubPRNumber, g.GitHubPRStatusTerminal)
	if err != nil && !errors.Is(err, domain.ErrSessionNotPersisted) {
		log.Warn("persist reconciled PR mirror failed; the next pass retries", "session", snap.Title, "err", err)
	}
}

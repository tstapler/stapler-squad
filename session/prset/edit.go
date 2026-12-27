package prset

import (
	"context"
	"errors"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// ErrPRPersisterUnavailable means a user PR edit needs a storage backend that
// can write link edits and none is wired.
var ErrPRPersisterUnavailable = errors.New("session: PR persister cannot edit links")

// SetEditor is the storage seam for user-driven PR set edits (detach, pin,
// manual attach). *Storage implements it; it is separate from PrSetPersister so
// automatic attach paths keep their narrower seam.
type SetEditor interface {
	// DetachSessionPR deletes the session's link and writes its tombstone in one transaction.
	DetachSessionPR(ctx context.Context, sessionUUID string, ref domain.PRRef) error
	SetSessionPRPinned(ctx context.Context, sessionUUID string, ref domain.PRRef, pinned bool) error
	ClearSessionPRTombstone(ctx context.Context, sessionUUID string, ref domain.PRRef) error
}

// editorLocked returns the editor and the serialized persist section. The caller
// holds the persist lock.
func (t Tracker) editorLocked() (SetEditor, error) {
	ed, ok := t.state.persister.(SetEditor)
	if !ok || ed == nil {
		return nil, ErrPRPersisterUnavailable
	}
	return ed, nil
}

// DetachPersisted is the user's "Not mine": the repository delete plus
// tombstone commit first, then the in-memory set and the legacy mirror follow.
// A repository failure changes nothing in memory. It reports whether ref was in
// the set; a ref that is not attached writes nothing.
func (t Tracker) DetachPersisted(ctx context.Context, ref domain.PRRef) (bool, error) {
	if ref.IsZero() {
		return false, ErrZeroPRRef
	}
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	ed, err := t.editorLocked()
	if err != nil {
		return false, err
	}
	snap := t.host.Snapshot()
	if domain.IndexOfPR(snap.GitHub.PRs, ref) < 0 {
		return false, nil
	}
	if err := ed.DetachSessionPR(ctx, snap.UUID, ref); err != nil {
		return false, err
	}
	found := t.host.DetachPR(ref)
	t.persistMirrorLocked()
	log.Info("session PR detached by user", "session", snap.Title, "pr", ref.String())
	return found, nil
}

// PinPersisted pins or unpins ref (pinning clears every other pin), repository
// first so a failure leaves the in-memory active PR untouched.
func (t Tracker) PinPersisted(ctx context.Context, ref domain.PRRef, pinned bool) error {
	if ref.IsZero() {
		return ErrZeroPRRef
	}
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	ed, err := t.editorLocked()
	if err != nil {
		return err
	}
	snap := t.host.Snapshot()
	if domain.IndexOfPR(snap.GitHub.PRs, ref) < 0 {
		return ErrPRNotAttached
	}
	if err := ed.SetSessionPRPinned(ctx, snap.UUID, ref, pinned); err != nil {
		return err
	}
	t.host.PinPR(ref, pinned)
	t.persistMirrorLocked()
	RecordPRPin(pinned)
	log.Info("session pr pinned", "session", snap.Title, "pr", ref.String(), "pinned", pinned)
	return nil
}

// AttachManual attaches ref on the user's explicit request: it first clears
// this session's tombstone for ref (a manual attach overrides an earlier detach)
// and then attaches with source manual.
func (t Tracker) AttachManual(ctx context.Context, ref domain.PRRef, initial domain.PRInitial) error {
	t.state.mu.Lock()
	ed, err := t.editorLocked()
	if err == nil {
		err = ed.ClearSessionPRTombstone(ctx, t.host.Snapshot().UUID, ref)
	}
	t.state.mu.Unlock() // AttachPR takes the same lock to persist
	if err != nil {
		return err
	}
	return t.host.AttachPR(ref, domain.AttachSourceManual, initial)
}

// ErrPRNotAttached means the PR is not in the session's set.
var ErrPRNotAttached = errors.New("session: pull request is not attached to this session")

// persistMirrorLocked writes the snapshot's legacy scalars. The caller holds
// the persist lock. A failure is logged, not returned: the next save or reconciler
// pass repairs the mirror.
func (t Tracker) persistMirrorLocked() {
	snap := t.host.Snapshot()
	g := snap.GitHub
	if err := t.state.persister.PersistPRMirror(snap.UUID, g.GitHubPRURL, g.GitHubPRNumber, g.GitHubPRStatusTerminal); err != nil && !errors.Is(err, domain.ErrSessionNotPersisted) {
		log.Warn("persist PR mirror after edit failed; the next pass retries", "session", snap.Title, "err", err)
	}
}

// Package prset is a session's pull-request surface outside the in-memory link set: the rules over
// a PR set, the poller metrics, the GitHub actions against a session's PRs, and persisting the set
// and its legacy mirror through the storage seams.
//
// Lock order: State's persist lock is taken before an actor command and never inside one. The
// persisted edits (DetachPersisted, PinPersisted) and the tombstoned branch of PersistAttach call
// Host methods that send to the actor while holding it; that is the one documented exception, and
// Storage also holds it across ToInstanceData. Never call a Tracker method from inside an actor
// command. prset imports neither session/instance nor the record layer.
package prset

import (
	"sync"
	"sync/atomic"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// Host is what a Tracker reads from, and calls back on, the session that owns the PR set.
type Host interface {
	Snapshot() *domain.InstanceSnapshot
	GitHub() repopath.GitHubMetadataView
	// AttachPR, DetachPR and PinPR change the in-memory set through the session's actor.
	AttachPR(ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial) error
	DetachPR(ref domain.PRRef) bool
	PinPR(ref domain.PRRef, pinned bool) bool
	// DetachInMemory drops ref from the in-memory set through the actor, without a return value.
	DetachInMemory(ref domain.PRRef)
}

// State is the per-session PR persist state: the persist lock, the storage seams and the pending
// marks the next full save writes. The zero value is ready to use.
type State struct {
	mu                   sync.Mutex
	persister            PrSetPersister
	actions              ActionClient
	persistPending       atomic.Bool
	terminalClearPending atomic.Bool
}

// TerminalClearPending reports a failed immediate clear of the stored terminal flag.
func (s *State) TerminalClearPending() bool { return s.terminalClearPending.Load() }

// SetPersistPendingForTest marks the PR set as not yet persisted.
func (s *State) SetPersistPendingForTest(v bool) { s.persistPending.Store(v) }

// Tracker is a view over a session's State and Host; it holds no state of its own.
type Tracker struct {
	state *State
	host  Host
}

// New returns the PR surface over state and host.
func New(state *State, host Host) Tracker { return Tracker{state: state, host: host} }

func (t Tracker) title() string { return t.host.Snapshot().Title }

// SetPersister injects the storage backend attach persists through.
func (t Tracker) SetPersister(p PrSetPersister) {
	t.state.mu.Lock()
	t.state.persister = p
	t.state.mu.Unlock()
}

// PersistPending reports that a PR set change has not reached the database; the next full save
// writes it.
func (t Tracker) PersistPending() bool { return t.state.persistPending.Load() }

// LockPersist takes the per-session PR persist lock and returns its unlock, so Storage can snapshot
// and write an instance without an attach persist landing an older mirror in between.
func (t Tracker) LockPersist() (unlock func()) {
	t.state.mu.Lock()
	return t.state.mu.Unlock
}

// MarkPersisted clears the pending PR-persist and terminal-clear marks after a full save wrote
// them. Call it while holding LockPersist.
func (t Tracker) MarkPersisted() {
	t.ClearPersistPending()
	t.state.terminalClearPending.Store(false)
}

// ClearPersistPending drops the pending-PR-persist mark once Storage has written it.
func (t Tracker) ClearPersistPending() { t.state.persistPending.Store(false) }

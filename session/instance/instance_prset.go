package instance

// Instance's side of session/prset: the Host port its Tracker calls back on.

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/prset"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// PRTracker returns the instance's PR surface: persisting the set and its mirror, and the GitHub
// actions against its PRs. Do not call it from inside an actor command (see prset's lock order).
func (i *Instance) PRTracker() prset.Tracker { return prset.New(&i.prState, prHost{i}) }

// prHost adapts Instance to prset.Host without widening Instance's own API.
type prHost struct{ i *Instance }

var _ prset.Host = prHost{}

func (h prHost) Snapshot() *domain.InstanceSnapshot { return h.i.Snapshot() }

func (h prHost) GitHub() repopath.GitHubMetadataView { return h.i.GitHub() }

func (h prHost) AttachPR(ref domain.PRRef, source domain.AttachSource, initial domain.PRInitial) error {
	return h.i.AttachPR(ref, source, initial)
}

func (h prHost) DetachPR(ref domain.PRRef) bool { return h.i.DetachPR(ref) }

func (h prHost) PinPR(ref domain.PRRef, pinned bool) bool { return h.i.PinPR(ref, pinned) }

func (h prHost) DetachInMemory(ref domain.PRRef) {
	_ = h.i.sendSyncErr(func(s *instanceState) error { detachPRLocked(s.inst, ref); return nil })
}

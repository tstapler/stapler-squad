package movestore

import "sync"

// Failpoint names inside CommitFence, in write order. A test arms one to fail the
// transaction after the write that precedes it.
const (
	FPFenceAfterOwnership = "fence_after_ownership"
	FPFenceAfterPhase     = "fence_after_phase"
	FPFenceBeforeArchive  = "fence_before_archive"
)

// Failpoints is a per-store registry of injected errors. The zero value arms nothing,
// and a nil *Failpoints is valid and inert, so production code carries no cost.
type Failpoints struct {
	mu   sync.Mutex
	errs map[string]error
}

// Set arms name to return err the next time and every time it is hit.
func (f *Failpoints) Set(name string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errs == nil {
		f.errs = map[string]error{}
	}
	f.errs[name] = err
}

// Hit returns the error armed for name, or nil.
func (f *Failpoints) Hit(name string) error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errs[name]
}

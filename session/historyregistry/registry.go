// Package historyregistry resolves a program string to the conversation-history adapter that
// handles it. It sits below session/instance so Instance can resolve adapters without naming
// the concrete ones, which stay in session/historyadapters.
package historyregistry

import "errors"

// ErrNoAdapter means no registered adapter claims one (or both) sides of a history port, e.g.
// aider, bash or the real Gemini CLI. Callers treat it as an expected, low-severity no-op.
var ErrNoAdapter = errors.New("no history adapter resolves for this program")

// Adapter is the part of a history adapter the registry needs to pick one.
type Adapter interface {
	Name() string
	CanHandle(program string) bool
}

// Registry resolves a program to the first adapter whose CanHandle claims it, in registration
// order. Order is the priority for programs more than one adapter matches (e.g.
// "antigravity-claude" resolves to claude).
type Registry[A Adapter] struct {
	adapters []A
}

// New builds a registry; an empty list is a wiring bug, so it errors.
func New[A Adapter](adapters ...A) (*Registry[A], error) {
	if len(adapters) == 0 {
		return nil, errors.New("history adapter registry needs at least one adapter")
	}
	return &Registry[A]{adapters: append([]A(nil), adapters...)}, nil
}

// Resolve returns the first adapter that claims program and whether one did.
func (r *Registry[A]) Resolve(program string) (A, bool) {
	for _, a := range r.adapters {
		if a.CanHandle(program) {
			return a, true
		}
	}
	var none A
	return none, false
}

// Handles reports whether any adapter claims program.
func (r *Registry[A]) Handles(program string) bool {
	_, ok := r.Resolve(program)
	return ok
}

// CrossesAdapters reports whether the two programs resolve to two distinct adapters.
func (r *Registry[A]) CrossesAdapters(oldProgram, newProgram string) bool {
	src, srcOK := r.Resolve(oldProgram)
	dst, dstOK := r.Resolve(newProgram)
	return srcOK && dstOK && src.Name() != dst.Name()
}

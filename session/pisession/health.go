package pisession

import "sync"

// healthForgetterMu guards healthForgetter. Mirrors
// server/adapters/instance_adapter.go's piExtensionHealthResolverMu /
// hook_injector.go's hookBaseURLFnMu.
var (
	healthForgetterMu sync.Mutex
	healthForgetter   func(sessionID string)
)

// SetPiExtensionHealthForgetter wires PiExtensionHealthTracker.Forget into session
// destroy, so the tracker's map does not grow without bound. It is injected by
// server.go because this layer cannot import server/services. A nil fn makes
// destroy skip the call, which is right for tests and unwired callers.
func SetPiExtensionHealthForgetter(fn func(sessionID string)) {
	healthForgetterMu.Lock()
	defer healthForgetterMu.Unlock()
	healthForgetter = fn
}

// PiExtensionHealthForgetter returns the currently wired forgetter, or nil.
func PiExtensionHealthForgetter() func(sessionID string) {
	healthForgetterMu.Lock()
	defer healthForgetterMu.Unlock()
	return healthForgetter
}

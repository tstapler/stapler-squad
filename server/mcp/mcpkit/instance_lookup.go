package mcpkit

import (
	"fmt"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
)

// FindInstanceByIDInStore finds an instance by session title/ID from store.
// Shared by goalHandlers and BacklogHandlers (both carry a
// session.InstanceStore field) so the lookup body exists exactly once rather
// than being copy-pasted onto each new handler struct that needs it.
func FindInstanceByIDInStore(store session.InstanceStore, sessionID string) (*instance.Instance, *mcpgo.CallToolResult) {
	instances, err := store.LoadInstances()
	if err != nil {
		return nil, ErrResult(ErrInternalError, "failed to load sessions", "")
	}
	for _, inst := range instances {
		if inst.MatchesID(sessionID) {
			return inst, nil
		}
	}
	return nil, ErrResult(ErrSessionNotFound, fmt.Sprintf("session %q not found", sessionID), "Use list_sessions to find available sessions.")
}

// FindInstanceByUUIDInStore finds an instance by its UUID. Returns nil, nil
// if not found (non-fatal) — see findInstanceByIDInStore's doc comment for
// why this is a shared free function rather than a per-handler method body.
func FindInstanceByUUIDInStore(store session.InstanceStore, uuid string) (*instance.Instance, *mcpgo.CallToolResult) {
	instances, err := store.LoadInstances()
	if err != nil {
		return nil, nil
	}
	for _, inst := range instances {
		if inst.UUID == uuid {
			return inst, nil
		}
	}
	return nil, nil
}

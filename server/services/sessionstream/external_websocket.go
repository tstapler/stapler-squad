package sessionstream

// ExternalWebSocketHandler provides approval monitoring endpoints for external sessions.
//
// NOTE: The terminal streaming functionality (HandleWebSocket, HandleResize, HandleListSessions)
// has been migrated to the unified ConnectRPC WebSocket handler in connectrpc_websocket.go.
// External sessions now use the same /api/session.v1.SessionService/StreamTerminal endpoint
// as managed sessions, with automatic session type detection via resolveSession().
//
// This file retains only the approval-related handlers which are still needed for
// external session permission management.
//
// See: docs/tasks/unified-websocket-streaming.md

import (
	"encoding/json"
	"fmt"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/external"
	"net/http"
)

// ExternalWebSocketHandler handles approval monitoring for external mux sessions.
// Terminal streaming has been migrated to the unified ConnectRPC WebSocket handler.
type ExternalWebSocketHandler struct {
	discovery       *external.ExternalSessionDiscovery
	approvalMonitor *external.ExternalApprovalMonitor
	eventBus        *events.EventBus
}

// NewExternalWebSocketHandler creates a new handler for external session approval monitoring.
// Note: tmuxStreamerManager parameter is kept for backward compatibility but is no longer used
// since terminal streaming has been migrated to the unified ConnectRPC WebSocket handler.
func NewExternalWebSocketHandler(
	discovery *external.ExternalSessionDiscovery,
	tmuxStreamerManager *external.ExternalTmuxStreamerManager,
	approvalMonitor *external.ExternalApprovalMonitor,
	eventBus *events.EventBus,
) *ExternalWebSocketHandler {
	// tmuxStreamerManager is intentionally unused - streaming migrated to connectrpc_websocket.go
	_ = tmuxStreamerManager
	return &ExternalWebSocketHandler{
		discovery:       discovery,
		approvalMonitor: approvalMonitor,
		eventBus:        eventBus,
	}
}

// HandleApprovals returns pending approvals for an external session
func (h *ExternalWebSocketHandler) HandleApprovals(w http.ResponseWriter, r *http.Request) {
	socketPath := r.URL.Query().Get("socket_path")

	var pending map[string][]*detection.ApprovalRequest

	if socketPath != "" {
		// Get approvals for specific session
		approvals := h.approvalMonitor.GetPendingApprovals(socketPath)
		if approvals != nil {
			pending = map[string][]*detection.ApprovalRequest{socketPath: approvals}
		}
	} else {
		// Get all pending approvals
		pending = h.approvalMonitor.GetAllPendingApprovals()
	}

	body, err := approvalCountsJSON(pending)
	if err != nil {
		http.Error(w, "failed to encode approvals", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// approvalCountsJSON encodes socket path -> pending count; encoding/json escapes
// the path, which arrives from a query parameter.
func approvalCountsJSON(pending map[string][]*detection.ApprovalRequest) ([]byte, error) {
	counts := make(map[string]int, len(pending))
	for path, approvals := range pending {
		counts[path] = len(approvals)
	}
	return json.Marshal(counts)
}

// HandleApprovalResponse handles user response to an approval request
func (h *ExternalWebSocketHandler) HandleApprovalResponse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	socketPath := r.URL.Query().Get("socket_path")
	requestID := r.URL.Query().Get("request_id")
	approved := r.URL.Query().Get("approved") == "true"

	if socketPath == "" || requestID == "" {
		http.Error(w, "socket_path and request_id parameters required", http.StatusBadRequest)
		return
	}

	// Mark approval as handled
	if err := h.approvalMonitor.MarkApprovalHandled(socketPath, requestID, approved); err != nil {
		http.Error(w, fmt.Sprintf("Failed to handle approval: %v", err), http.StatusInternalServerError)
		return
	}

	// If approved, we could optionally send input to the session here
	// For now, the user needs to manually interact with the terminal

	w.WriteHeader(http.StatusOK)
}

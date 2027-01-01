// Package statusmgr tracks the claude controller or pi status source of each session and
// derives its extended status. It never imports session, session/instance or server.
package statusmgr

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/puzpuzpuz/xsync/v4"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
)

// StatusSubject is what GetStatus reads from a session.
type StatusSubject interface {
	// GetTitle is the live title the controller and pi source maps are keyed by.
	GetTitle() string
	Snapshot() *domain.InstanceSnapshot
}

// PiSource is the status a pi session reports in place of a claude controller.
// session/pisession implements it; it is declared here because pisession imports statusmgr.
type PiSource interface {
	CurrentStatus() detection.DetectedStatus
	StatusContext() string
}

// InstanceStatusInfo provides extended status information for an instance.
type InstanceStatusInfo struct {
	BasicStatus        domain.Status            // Creating, Active, Paused, Stopped, Hibernated
	ClaudeStatus       detection.DetectedStatus // If claudectl.ClaudeController is active
	StatusContext      string                   // Context/details about current status (e.g., error message)
	PendingApprovals   int                      // Number of pending approvals
	QueuedCommands     int                      // Number of queued commands
	LastCommandStatus  string                   // Status of last command
	IsControllerActive bool                     // Whether claudectl.ClaudeController is running
	IdleState          detection.IdleStateInfo  // NEW: Idle state information
	// SubagentCount is the count of background agents/shells/monitors from the
	// WaitingForAgent detector; 0 unless ClaudeStatus == detection.StatusWaitingForAgent.
	SubagentCount int
}

// InstanceStatusManager manages status information for instances.
type InstanceStatusManager struct {
	// ponytail: xsync.Map replaces map+RWMutex — lock-free reads on the hot GetStatus path
	controllers *xsync.Map[string, *claudectl.ClaudeController]

	// piSources holds registered pi status sources, keyed by instance title —
	// a parallel map to controllers, not a shared interface. See plan.md's
	// Pattern Decisions table: pi status is a purpose-built event-to-status
	// mapping (session/pisession/status_source.go) with no PTY-scraping, queued
	// commands, or subagent concepts, so unifying it behind
	// claudectl.ClaudeController's interface would force those concepts onto pi for
	// no benefit.
	piSources *xsync.Map[string, PiSource]

	// approvalProviderMu guards approvalProvider, set at most once during
	// startup wiring (see server/dependencies.go) and read on every
	// GetStatus() call for a pi-fallback instance — mirrors
	// ReviewQueuePoller's approvalProvider field/mutex pattern
	// (session/review_queue_poller.go).
	approvalProviderMu sync.RWMutex
	approvalProvider   domain.ApprovalMetadataProvider
}

// NewInstanceStatusManager creates a new status manager.
func NewInstanceStatusManager() *InstanceStatusManager {
	return &InstanceStatusManager{
		controllers: xsync.NewMap[string, *claudectl.ClaudeController](),
		piSources:   xsync.NewMap[string, PiSource](),
	}
}

// RegisterPiStatusSource registers a pi status source for an instance. Mirrors
// RegisterController.
func (ism *InstanceStatusManager) RegisterPiStatusSource(instanceTitle string, source PiSource) {
	// A nil pointer in a non-nil interface would pass GetStatus's nil check and be called.
	if v := reflect.ValueOf(source); v.Kind() == reflect.Pointer && v.IsNil() {
		source = nil
	}
	ism.piSources.Store(instanceTitle, source)
	log.Debug("registered pi status source", "session", instanceTitle, "count", ism.piSources.Size())
}

// UnregisterPiStatusSource removes a pi status source for an instance. Mirrors
// UnregisterController.
func (ism *InstanceStatusManager) UnregisterPiStatusSource(instanceTitle string) {
	ism.piSources.Delete(instanceTitle)
}

// GetPiStatusSource retrieves the pi status source for an instance.
func (ism *InstanceStatusManager) GetPiStatusSource(instanceTitle string) (PiSource, bool) {
	return ism.piSources.Load(instanceTitle)
}

// SetApprovalProvider wires the shared pending-approval lookup (backed by
// *approvalkit.ApprovalStore in production — see server/dependencies.go) used
// by GetStatus()'s pi-fallback branch to override an inferred Idle status
// with NeedsApproval (Story 5.3.1). Optional: GetStatus() skips the override
// entirely when no provider has been set (e.g. in tests that don't need it).
func (ism *InstanceStatusManager) SetApprovalProvider(provider domain.ApprovalMetadataProvider) {
	ism.approvalProviderMu.Lock()
	defer ism.approvalProviderMu.Unlock()
	ism.approvalProvider = provider
}

func (ism *InstanceStatusManager) getApprovalProvider() domain.ApprovalMetadataProvider {
	ism.approvalProviderMu.RLock()
	defer ism.approvalProviderMu.RUnlock()
	return ism.approvalProvider
}

// HasPendingApproval reports whether a hook is waiting for a decision under any of the
// session ids. Orphaned records have no waiting hook and do not count.
func (ism *InstanceStatusManager) HasPendingApproval(sessionIDs ...string) bool {
	provider := ism.getApprovalProvider()
	if provider == nil {
		return false
	}
	for _, id := range sessionIDs {
		if id == "" {
			continue
		}
		for _, a := range provider.GetApprovalMetadataBySession(id) {
			if !a.Orphaned {
				return true
			}
		}
	}
	return false
}

// RegisterController registers a controller for an instance.
func (ism *InstanceStatusManager) RegisterController(instanceTitle string, controller *claudectl.ClaudeController) {
	ism.controllers.Store(instanceTitle, controller)
	log.Debug("registered controller", "session", instanceTitle, "count", ism.controllers.Size())
}

// UnregisterController removes a controller for an instance.
func (ism *InstanceStatusManager) UnregisterController(instanceTitle string) {
	ism.controllers.Delete(instanceTitle)
}

// GetController retrieves a controller for an instance.
func (ism *InstanceStatusManager) GetController(instanceTitle string) (*claudectl.ClaudeController, bool) {
	return ism.controllers.Load(instanceTitle)
}

// GetAllControllers returns all registered controllers.
func (ism *InstanceStatusManager) GetAllControllers() map[string]*claudectl.ClaudeController {
	out := make(map[string]*claudectl.ClaudeController, ism.controllers.Size())
	ism.controllers.Range(func(k string, v *claudectl.ClaudeController) bool {
		out[k] = v
		return true
	})
	return out
}

// GetStatus retrieves comprehensive status for an instance.
func (ism *InstanceStatusManager) GetStatus(instance StatusSubject) InstanceStatusInfo {
	controller, exists := ism.controllers.Load(instance.GetTitle())

	info := InstanceStatusInfo{
		// Snapshot(), not the live Status field — an unguarded read of it doesn't
		// synchronize with actor commands' direct field writes (see
		// Instance.GetStatus's doc comment).
		BasicStatus:        instance.Snapshot().Status,
		IsControllerActive: exists && controller != nil && controller.IsStarted(),
	}

	if info.IsControllerActive {
		// Combined call: one hash + one cache read covers both status and idle state.
		claudeStatus, statusContext, idleInfo, subagentCount := controller.GetStatusAndIdleInfo()
		info.ClaudeStatus = claudeStatus
		info.StatusContext = statusContext
		info.IdleState = idleInfo
		info.SubagentCount = subagentCount

		info.QueuedCommands = controller.GetQueuedCommandsCount()

		currentCmd := controller.GetCurrentCommand()
		if currentCmd != nil {
			info.LastCommandStatus = "Executing: " + currentCmd.Text
		}

		return info
	}

	// No Claude controller registered — fall back to a pi status source if one
	// is registered for this instance (Story 5.2.2). This is a parallel
	// lookup, not a shared-interface dispatch — see the Pattern Decision on
	// the piSources field.
	if src, ok := ism.piSources.Load(instance.GetTitle()); ok && src != nil {
		info.ClaudeStatus = src.CurrentStatus()
		info.StatusContext = src.StatusContext()
		info.IsControllerActive = true
		// QueuedCommands, SubagentCount, and LastCommandStatus intentionally
		// stay at their zero value: pi has no queued-command or subagent
		// concepts (Pattern Decision, plan.md Epic 5.2).

		// Story 5.3.1: don't show "idle" while pi is actually blocked on a
		// pending human approval decision. PendingApproval.SessionID is
		// stored as the session's stable ID — UUID when present, Title only
		// as a fallback (see ApprovalHandler.resolveSessionID) — so look up
		// by UUID first, then Title, mirroring
		// ReviewQueuePoller.pollOnce's identical fallback.
		if info.ClaudeStatus == detection.StatusIdle {
			if provider := ism.getApprovalProvider(); provider != nil {
				snap := instance.Snapshot()
				approvals := provider.GetApprovalMetadataBySession(snap.UUID)
				if len(approvals) == 0 && snap.UUID != snap.Title {
					approvals = provider.GetApprovalMetadataBySession(snap.Title)
				}
				if len(approvals) > 0 {
					info.ClaudeStatus = detection.StatusNeedsApproval
					info.PendingApprovals = len(approvals)
				}
			}
		}
	}

	return info
}

// GetStatusIcon returns an icon representing the instance status.
func (info InstanceStatusInfo) GetStatusIcon() string {
	if !info.IsControllerActive {
		switch info.BasicStatus {
		case domain.Active:
			return "●" // Active but no controller
		case domain.Paused:
			return "⏸"
		case domain.Hibernated:
			return "❄"
		default:
			return "?"
		}
	}

	// Controller active - use Claude status
	switch info.ClaudeStatus {
	case detection.StatusReady:
		return "●" // Ready
	case detection.StatusProcessing:
		return "◐" // Working
	case detection.StatusNeedsApproval:
		return "❗" // Needs attention
	case detection.StatusInputRequired:
		return "⌨" // Waiting for input
	case detection.StatusWaitingForAgent:
		return "⏳" // Waiting for background agent
	case detection.StatusCompacting:
		return "⟳" // Compacting context
	case detection.StatusError:
		return "✖" // Error
	default:
		return "●"
	}
}

// GetStatusDescription returns a human-readable status description.
func (info InstanceStatusInfo) GetStatusDescription() string {
	if !info.IsControllerActive {
		switch info.BasicStatus {
		case domain.Active:
			return "Active"
		case domain.Creating:
			return "Creating"
		case domain.Paused:
			return "Paused"
		case domain.Stopped:
			return "Stopped"
		case domain.Hibernated:
			return "Hibernated"
		case domain.Crashed:
			return "Crashed"
		case domain.PermanentlyFailed:
			return "Failed"
		default:
			return "Unknown"
		}
	}

	var desc string
	switch info.ClaudeStatus {
	case detection.StatusReady:
		desc = "Ready"
	case detection.StatusProcessing:
		desc = "Processing"
	case detection.StatusExecuting:
		desc = "Executing"
	case detection.StatusIdle:
		desc = "Idle"
	case detection.StatusNeedsApproval:
		desc = "Needs Approval"
	case detection.StatusInputRequired:
		desc = "Needs Input"
	case detection.StatusSuccess:
		desc = "Completed"
	case detection.StatusWaitingForAgent:
		desc = "Waiting for Agent"
	case detection.StatusCompacting:
		desc = "Compacting"
	case detection.StatusTestsFailing:
		desc = "Tests Failing"
	case detection.StatusError:
		desc = "Error"
	default:
		desc = "Unknown"
	}

	if info.QueuedCommands > 0 {
		desc += fmt.Sprintf(" (%d queued)", info.QueuedCommands)
	}

	if info.PendingApprovals > 0 {
		desc += fmt.Sprintf(" [%d approvals]", info.PendingApprovals)
	}

	return desc
}

// HasPendingWork returns true if the instance has pending commands or approvals.
func (info InstanceStatusInfo) HasPendingWork() bool {
	return info.QueuedCommands > 0 || info.PendingApprovals > 0
}

// IsWaitingForUser returns true if the instance is waiting for user input.
func (info InstanceStatusInfo) IsWaitingForUser() bool {
	return info.ClaudeStatus == detection.StatusNeedsApproval ||
		info.ClaudeStatus == detection.StatusInputRequired ||
		info.PendingApprovals > 0
}

// NeedsAttention returns true if the instance requires user attention.
func (info InstanceStatusInfo) NeedsAttention() bool {
	return info.IsWaitingForUser() ||
		info.ClaudeStatus == detection.StatusError ||
		info.ClaudeStatus == detection.StatusTestsFailing
}

// GetColorCode returns a color code for the status (for lipgloss styling).
func (info InstanceStatusInfo) GetColorCode() string {
	if info.ClaudeStatus == detection.StatusError {
		return "196" // Red
	}

	if info.NeedsAttention() {
		return "214" // Orange
	}

	if info.ClaudeStatus == detection.StatusProcessing || info.ClaudeStatus == detection.StatusWaitingForAgent {
		return "39" // Blue
	}

	if info.BasicStatus == domain.Active && info.IsControllerActive {
		return "82" // Green
	}

	if info.BasicStatus == domain.Paused || info.BasicStatus == domain.Hibernated {
		return "240" // Gray
	}

	return "250" // Default gray
}

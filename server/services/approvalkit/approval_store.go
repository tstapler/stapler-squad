package approvalkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Resolve refusals: the decision cannot reach the agent, so it was not delivered.
var (
	ErrApprovalOrphaned = errors.New("the server restarted while this request was waiting, so nothing is listening for the answer; answer it in the session's terminal")
	ErrApprovalExpired  = errors.New("the request stopped waiting for an answer; answer it in the session's terminal")
)

// ApprovalDecision is the user's response to a pending approval.
type ApprovalDecision struct {
	Behavior string // "allow" or "deny"
	Message  string // Optional reason shown to Claude on deny
}

// PendingApproval represents an in-flight hook approval waiting for a user decision.
type PendingApproval struct {
	ID              string
	SessionID       string // stapler-squad session title (mapped from hook)
	ClaudeSessionID string // Claude Code's internal session_id
	ToolName        string
	ToolInput       map[string]interface{}
	Cwd             string
	PermissionMode  string
	CreatedAt       time.Time
	ExpiresAt       time.Time

	// EscalationReason and EscalationCategory capture why this request was escalated
	// for manual review, set once at creation from classifier.EscalationReasonText /
	// classifier.CategorizeEscalationRuleID. Empty for approvals created before this
	// field existed (loaded from disk) — never re-derived after creation.
	EscalationReason   string
	EscalationCategory string

	// RiskLevel is the classifier-assigned risk level ("low"/"medium"/"high"/"critical"),
	// captured once at creation via escalation.RiskLevel.Label() — never re-derived
	// after creation (matches EscalationReason/EscalationCategory). "" means "not recorded"
	// (approvals created before this field existed, or when the classifier was unreachable) —
	// never treated as a fallback to "low".
	RiskLevel string

	// Orphaned is true for approvals loaded from disk after a server restart.
	// These have no live HTTP connection, so they cannot be resolved via the decision channel.
	Orphaned bool

	// decisionCh receives exactly one user decision. Buffered to allow non-blocking send.
	// Nil for orphaned approvals (loaded from disk after restart).
	decisionCh chan ApprovalDecision
}

// Decisions returns the channel that receives the one user decision for this approval.
// Nil for orphaned approvals and for approvals not yet passed to ApprovalStore.Create;
// receiving from a nil channel blocks forever, as the unexported field did.
// Call it only after Create returned, from the creating goroutine: the read is unlocked.
func (a *PendingApproval) Decisions() <-chan ApprovalDecision {
	return a.decisionCh
}

// PersistedApproval is the JSON-serializable representation of a PendingApproval for disk storage.
type PersistedApproval struct {
	ID                 string                 `json:"id"`
	SessionID          string                 `json:"session_id"`
	ClaudeSessionID    string                 `json:"claude_session_id"`
	ToolName           string                 `json:"tool_name"`
	ToolInput          map[string]interface{} `json:"tool_input"`
	Cwd                string                 `json:"cwd"`
	PermissionMode     string                 `json:"permission_mode"`
	CreatedAt          time.Time              `json:"created_at"`
	ExpiresAt          time.Time              `json:"expires_at"`
	EscalationReason   string                 `json:"escalation_reason,omitempty"`
	EscalationCategory string                 `json:"escalation_category,omitempty"`
	RiskLevel          string                 `json:"risk_level,omitempty"`
	Orphaned           bool                   `json:"orphaned"`
}

// orphanedCleanupThreshold is the maximum age for orphaned approvals before they are cleaned up.
const orphanedCleanupThreshold = 4 * time.Hour

// ApprovalStore manages pending approval requests with thread-safe access.
type ApprovalStore struct {
	mu        sync.RWMutex
	pending   map[string]*PendingApproval // keyed by approval ID
	bySession map[string][]string         // session ID -> approval IDs
	filePath  string                      // path to pending_approvals.json (empty disables persistence)

	// humanResolving tracks approval IDs with a human-initiated resolution
	// currently in flight, so a concurrent rule-reconciliation pass can detect
	// and defer to it instead of racing Resolve()'s mutex (research/ux.md:
	// "favor the human, not the automation"). Guarded by mu, same as
	// pending/bySession.
	humanResolving map[string]struct{}

	// deliveryCheck, when it returns true, makes Resolve refuse a decision no hook can receive.
	deliveryCheck func() bool
}

// SetDeliveryCheck installs the live switch for the delivery check; unset means off.
func (s *ApprovalStore) SetDeliveryCheck(on func() bool) { s.deliveryCheck = on }

// NewApprovalStore creates a new ApprovalStore.
// If filePath is non-empty, persisted approvals are loaded from disk and marked as orphaned.
func NewApprovalStore(filePath string) *ApprovalStore {
	s := &ApprovalStore{
		pending:        make(map[string]*PendingApproval),
		bySession:      make(map[string][]string),
		humanResolving: make(map[string]struct{}),
		filePath:       filePath,
	}
	if filePath != "" {
		if err := s.loadFromDisk(); err != nil {
			log.Warn("[ApprovalPersistence] failed to load persisted approvals (starting with empty state)", "path", filePath, "err", err)
		}
	}
	return s
}

// Create adds a new pending approval to the store and initializes its decision channel.
func (s *ApprovalStore) Create(a *PendingApproval) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if a.ID == "" {
		return fmt.Errorf("approval ID is required")
	}
	if _, exists := s.pending[a.ID]; exists {
		return fmt.Errorf("approval %s already exists", a.ID)
	}

	a.decisionCh = make(chan ApprovalDecision, 1)
	s.pending[a.ID] = a
	s.bySession[a.SessionID] = append(s.bySession[a.SessionID], a.ID)

	s.persistToDiskLocked()
	return nil
}

// Get retrieves a pending approval by ID.
func (s *ApprovalStore) Get(id string) (*PendingApproval, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.pending[id]
	return a, ok
}

// GetBySession returns all pending approvals for a given session.
func (s *ApprovalStore) GetBySession(sessionID string) []*PendingApproval {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.bySession[sessionID]
	result := make([]*PendingApproval, 0, len(ids))
	for _, id := range ids {
		if a, ok := s.pending[id]; ok {
			result = append(result, a)
		}
	}
	return result
}

// ListAll returns all currently pending approvals.
func (s *ApprovalStore) ListAll() []*PendingApproval {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*PendingApproval, 0, len(s.pending))
	for _, a := range s.pending {
		result = append(result, a)
	}
	return result
}

// GetApprovalMetadataBySession implements session.ApprovalMetadataProvider.
// Returns approval metadata for all pending approvals matching the given session ID.
func (s *ApprovalStore) GetApprovalMetadataBySession(sessionID string) []domain.ApprovalMetadata {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.bySession[sessionID]
	result := make([]domain.ApprovalMetadata, 0, len(ids))
	for _, id := range ids {
		if a, ok := s.pending[id]; ok {
			result = append(result, domain.ApprovalMetadata{
				ApprovalID:         a.ID,
				ToolName:           a.ToolName,
				ToolInput:          a.ToolInput,
				Cwd:                a.Cwd,
				Orphaned:           a.Orphaned,
				CreatedAt:          a.CreatedAt,
				EscalationReason:   a.EscalationReason,
				EscalationCategory: a.EscalationCategory,
				RiskLevel:          a.RiskLevel,
			})
		}
	}
	return result
}

// MarkHumanResolving records that a human-initiated resolution is in flight
// for id. Call as the very first step of the human resolution path — before
// any other work, including the CI-red-guard lookup — and always pair with a
// deferred ClearHumanResolving so the marker cannot leak past one call.
func (s *ApprovalStore) MarkHumanResolving(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.humanResolving[id] = struct{}{}
}

// ClearHumanResolving removes the in-flight marker set by MarkHumanResolving.
// Safe to call even if id was never marked (no-op).
func (s *ApprovalStore) ClearHumanResolving(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.humanResolving, id)
}

// IsHumanResolving reports whether a human-initiated resolution is currently
// in flight for id.
func (s *ApprovalStore) IsHumanResolving(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.humanResolving[id]
	return ok
}

// Resolve sends a decision to the pending approval and removes it from the store.
// It returns nil only when the decision was handed to a waiting hook handler.
// ErrApprovalOrphaned also removes the record (nothing will ever wait on it);
// ErrApprovalExpired leaves it for the handler or CleanupExpired to retire.
func (s *ApprovalStore) Resolve(id string, decision ApprovalDecision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.pending[id]
	if !ok {
		return fmt.Errorf("approval %s not found or already resolved", id)
	}
	orphaned := a.Orphaned || a.decisionCh == nil
	checked := s.deliveryCheck != nil && s.deliveryCheck()
	if checked && !orphaned && !a.ExpiresAt.IsZero() && !time.Now().Before(a.ExpiresAt) {
		return ErrApprovalExpired
	}
	delete(s.pending, id)
	s.removeFromSessionIndex(a.SessionID, id)
	s.persistToDiskLocked()

	if orphaned {
		log.Info("[ApprovalPersistence] removed orphaned approval", "approval_id", id, "session", a.SessionID)
		if checked {
			return ErrApprovalOrphaned
		}
		return nil
	}

	// Send decision non-blocking (channel is buffered with capacity 1)
	select {
	case a.decisionCh <- decision:
		return nil
	default:
		return fmt.Errorf("approval %s channel full (already resolved)", id)
	}
}

// Remove removes an approval from the store without sending a decision.
// The pending HTTP handler will detect context cancellation or its own timeout.
func (s *ApprovalStore) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.pending[id]
	if !ok {
		return
	}
	delete(s.pending, id)
	s.removeFromSessionIndex(a.SessionID, id)
	s.persistToDiskLocked()
}

// CancelSession denies all pending approvals for a session (e.g., on restart).
func (s *ApprovalStore) CancelSession(sessionID string) []string {
	s.mu.Lock()
	ids := s.bySession[sessionID]
	var approvals []*PendingApproval
	for _, id := range ids {
		if a, ok := s.pending[id]; ok {
			approvals = append(approvals, a)
			delete(s.pending, id)
		}
	}
	delete(s.bySession, sessionID)
	s.persistToDiskLocked()
	s.mu.Unlock()

	var cancelled []string
	for _, a := range approvals {
		cancelled = append(cancelled, a.ID)
		if a.Orphaned || a.decisionCh == nil {
			continue
		}
		select {
		case a.decisionCh <- ApprovalDecision{Behavior: "deny", Message: "Session restarted"}:
		default:
		}
	}
	return cancelled
}

// CleanupExpired removes approvals past their ExpiresAt and denies them with a timeout message.
// Also removes orphaned approvals older than orphanedCleanupThreshold (4 hours).
// Returns the IDs of cleaned-up approvals.
func (s *ApprovalStore) CleanupExpired() []string {
	now := time.Now()
	s.mu.Lock()

	var expired []*PendingApproval
	var orphanedCleaned []*PendingApproval
	for id, a := range s.pending {
		if !a.Orphaned && now.After(a.ExpiresAt) {
			expired = append(expired, a)
			delete(s.pending, id)
			s.removeFromSessionIndex(a.SessionID, id)
		} else if a.Orphaned && now.Sub(a.CreatedAt) > orphanedCleanupThreshold {
			orphanedCleaned = append(orphanedCleaned, a)
			delete(s.pending, id)
			s.removeFromSessionIndex(a.SessionID, id)
		}
	}
	if len(expired) > 0 || len(orphanedCleaned) > 0 {
		s.persistToDiskLocked()
	}
	s.mu.Unlock()

	ids := make([]string, 0, len(expired)+len(orphanedCleaned))
	for _, a := range expired {
		ids = append(ids, a.ID)
		if a.decisionCh != nil {
			select {
			case a.decisionCh <- ApprovalDecision{Behavior: "deny", Message: "Approval timed out. Please respond in the terminal."}:
			default:
			}
		}
	}
	for _, a := range orphanedCleaned {
		ids = append(ids, a.ID)
		log.Info("[ApprovalPersistence] cleaned up orphaned approval", "approval_id", a.ID, "session", a.SessionID, "age", now.Sub(a.CreatedAt).Round(time.Second))
	}
	return ids
}

// removeFromSessionIndex removes an approval ID from the bySession index.
// Must be called with mu held.
func (s *ApprovalStore) removeFromSessionIndex(sessionID, approvalID string) {
	ids := s.bySession[sessionID]
	newIDs := ids[:0]
	for _, id := range ids {
		if id != approvalID {
			newIDs = append(newIDs, id)
		}
	}
	if len(newIDs) == 0 {
		delete(s.bySession, sessionID)
	} else {
		s.bySession[sessionID] = newIDs
	}
}

// persistToDiskLocked writes all current pending approvals to disk using an atomic write pattern.
// Must be called with mu held (write lock). If filePath is empty, this is a no-op.
func (s *ApprovalStore) persistToDiskLocked() {
	if s.filePath == "" {
		return
	}

	persisted := make([]PersistedApproval, 0, len(s.pending))
	for _, a := range s.pending {
		persisted = append(persisted, PersistedApproval{
			ID:                 a.ID,
			SessionID:          a.SessionID,
			ClaudeSessionID:    a.ClaudeSessionID,
			ToolName:           a.ToolName,
			ToolInput:          a.ToolInput,
			Cwd:                a.Cwd,
			PermissionMode:     a.PermissionMode,
			CreatedAt:          a.CreatedAt,
			ExpiresAt:          a.ExpiresAt,
			EscalationReason:   a.EscalationReason,
			EscalationCategory: a.EscalationCategory,
			RiskLevel:          a.RiskLevel,
			Orphaned:           a.Orphaned,
		})
	}

	data, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		log.Error("[ApprovalPersistence] failed to marshal approvals", "err", err)
		return
	}

	// Ensure directory exists
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0750); err != nil {
		log.Error("[ApprovalPersistence] failed to create directory", "dir", dir, "err", err)
		return
	}

	// Atomic write: write to temp file, then rename
	tmpPath := s.filePath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0600); err != nil {
		log.Error("[ApprovalPersistence] failed to write temp file", "path", tmpPath, "err", err)
		return
	}
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		_ = os.Remove(tmpPath)
		log.Error("[ApprovalPersistence] failed to rename temp file", "dest", s.filePath, "err", err)
		return
	}

	log.Info("[ApprovalPersistence] persisted approvals", "count", len(persisted), "path", s.filePath)
}

// loadFromDisk loads persisted approvals from disk and marks them all as orphaned
// since their HTTP connections are gone after a server restart.
func (s *ApprovalStore) loadFromDisk() error {
	if s.filePath == "" {
		return nil
	}

	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			// No file yet -- that is fine on first boot.
			return nil
		}
		return fmt.Errorf("read %s: %w", s.filePath, err)
	}

	if len(data) == 0 {
		return nil
	}

	var persisted []PersistedApproval
	if err := json.Unmarshal(data, &persisted); err != nil {
		// Corrupt JSON -- log warning and start fresh (don't crash).
		log.Warn("[ApprovalPersistence] corrupt JSON, starting with empty state", "path", s.filePath, "err", err)
		return nil
	}

	loaded := 0
	for _, p := range persisted {
		if p.ID == "" {
			continue
		}
		a := &PendingApproval{
			ID:                 p.ID,
			SessionID:          p.SessionID,
			ClaudeSessionID:    p.ClaudeSessionID,
			ToolName:           p.ToolName,
			ToolInput:          p.ToolInput,
			Cwd:                p.Cwd,
			PermissionMode:     p.PermissionMode,
			CreatedAt:          p.CreatedAt,
			ExpiresAt:          p.ExpiresAt,
			EscalationReason:   p.EscalationReason,
			EscalationCategory: p.EscalationCategory,
			RiskLevel:          p.RiskLevel,
			Orphaned:           true, // Always mark as orphaned on load
			decisionCh:         nil,  // No live HTTP connection
		}
		s.pending[a.ID] = a
		s.bySession[a.SessionID] = append(s.bySession[a.SessionID], a.ID)
		loaded++
	}

	if loaded > 0 {
		log.Info("[ApprovalPersistence] loaded orphaned approvals", "count", loaded, "path", s.filePath)
	}
	return nil
}

// GetFilePath returns the file path used for persistence (for testing/wiring).
func (s *ApprovalStore) GetFilePath() string {
	return s.filePath
}

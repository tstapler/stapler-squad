package external

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/mux"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// ExternalSessionDiscovery discovers and manages external Claude sessions
// from ssq-mux multiplexed terminals.
type ExternalSessionDiscovery struct {
	discovery *mux.Discovery

	// External sessions discovered via mux
	sessions   map[string]*instance.Instance
	sessionsMu sync.RWMutex

	// Callbacks for session events (supports multiple callbacks)
	onSessionAddedCallbacks   []func(*instance.Instance)
	onSessionRemovedCallbacks []func(*instance.Instance)

	// Context for lifecycle management
	ctx    context.Context
	cancel context.CancelFunc

	// pollDone is closed when the polling goroutine launched by Start exits.
	pollDone <-chan struct{}
}

// NewExternalSessionDiscovery creates a new external session discovery service.
func NewExternalSessionDiscovery() *ExternalSessionDiscovery {
	return &ExternalSessionDiscovery{
		discovery: mux.NewDiscovery(),
		sessions:  make(map[string]*instance.Instance),
	}
}

// OnSessionAdded registers a callback for when a new external session is discovered.
// Multiple callbacks can be registered and will all be invoked.
func (e *ExternalSessionDiscovery) OnSessionAdded(callback func(*instance.Instance)) {
	e.onSessionAddedCallbacks = append(e.onSessionAddedCallbacks, callback)
}

// OnSessionRemoved registers a callback for when an external session is removed.
// Multiple callbacks can be registered and will all be invoked.
func (e *ExternalSessionDiscovery) OnSessionRemoved(callback func(*instance.Instance)) {
	e.onSessionRemovedCallbacks = append(e.onSessionRemovedCallbacks, callback)
}

// Start begins periodic discovery of external sessions.
func (e *ExternalSessionDiscovery) Start(interval time.Duration) {
	e.ctx, e.cancel = context.WithCancel(context.Background())

	// Register for discovery events
	e.discovery.OnSessionChange(func(discovered *mux.DiscoveredSession, isNew bool) {
		if isNew {
			e.handleNewSession(discovered)
		} else {
			e.handleRemovedSession(discovered)
		}
	})

	// Fast initial discovery via tmux user options (single tmux list-sessions call).
	// Run before polling so sessions are available immediately at startup.
	if _, err := e.discovery.ScanFromUserOptions(); err != nil {
		log.Warn("ScanFromUserOptions failed", "err", err)
	}

	// Start polling
	e.pollDone = e.discovery.StartPolling(e.ctx, interval)

	log.Info("external session discovery started", "interval", interval)
}

// Stop stops the discovery service.
func (e *ExternalSessionDiscovery) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	log.Info("external session discovery stopped")
}

// Wait blocks until the polling goroutine has exited, after Stop. It returns
// immediately if Start was never called.
func (e *ExternalSessionDiscovery) Wait() {
	if e.pollDone != nil {
		<-e.pollDone
	}
}

// GetSessions returns all currently discovered external sessions.
func (e *ExternalSessionDiscovery) GetSessions() []*instance.Instance {
	e.sessionsMu.RLock()
	defer e.sessionsMu.RUnlock()

	sessions := make([]*instance.Instance, 0, len(e.sessions))
	for _, session := range e.sessions {
		sessions = append(sessions, session)
	}
	return sessions
}

// GetSession returns a specific external session by socket path (deprecated - use GetSessionByTmux).
func (e *ExternalSessionDiscovery) GetSession(socketPath string) *instance.Instance {
	e.sessionsMu.RLock()
	defer e.sessionsMu.RUnlock()
	return e.sessions[socketPath]
}

// AddSessionForTest registers a discovered session without a mux socket.
func (e *ExternalSessionDiscovery) AddSessionForTest(socketPath string, inst *instance.Instance) {
	e.sessionsMu.Lock()
	defer e.sessionsMu.Unlock()
	e.sessions[socketPath] = inst
}

// GetSessionByTmux returns a specific external session by tmux session name.
func (e *ExternalSessionDiscovery) GetSessionByTmux(tmuxSessionName string) *instance.Instance {
	e.sessionsMu.RLock()
	defer e.sessionsMu.RUnlock()

	for _, inst := range e.sessions {
		if inst.ExternalMetadata != nil && inst.ExternalMetadata.TmuxSessionName == tmuxSessionName {
			return inst
		}
	}
	return nil
}

// handleNewSession creates an Instance wrapper for a newly discovered mux session.
func (e *ExternalSessionDiscovery) handleNewSession(discovered *mux.DiscoveredSession) {
	if discovered.Metadata == nil {
		log.Warn("discovered session without metadata", "path", discovered.SocketPath)
		return
	}

	// Skip sessions without tmux integration - we need this for unified streaming
	if discovered.Metadata.TmuxSession == "" {
		log.Warn("discovered session without tmux session name, cannot attach for unified streaming", "path", discovered.SocketPath)
		return
	}

	// Create a unique title for this external session
	title := generateExternalTitle(discovered.Metadata)

	// Create Instance wrapper
	now := time.Now()
	inst := instance.NewWithData(fields.Data{
		Title:        title,
		Path:         discovered.Metadata.Cwd,
		Program:      discovered.Metadata.Command,
		Status:       domain.Active,
		InstanceType: domain.InstanceTypeExternal,
		Backend:      domain.BackendTmux, // wraps an existing tmux session; no global selection may re-route it
		Category:     "External",
		Tags:         []string{"external", "mux"},
		CreatedAt:    now, // Initialize timestamps to avoid stale notifications
		UpdatedAt:    now,
		ReviewState: domain.ReviewState{
			LastTerminalUpdate:   now,
			LastMeaningfulOutput: now, // Initialize to now - external sessions have output when discovered
		},
		ExternalMetadata: &domain.ExternalInstanceMetadata{
			MuxSocketPath:   discovered.SocketPath,
			MuxEnabled:      true,
			SourceTerminal:  guessSourceTerminal(discovered.Metadata),
			DiscoveredAt:    now,
			LastSeen:        now,
			OriginalPID:     discovered.Metadata.PID,
			TmuxSessionName: discovered.Metadata.TmuxSession, // For unified tmux control
		},
		// Use mux permissions which enable destroy (unified architecture)
		Permissions: instance.GetMuxExternalPermissions(),
	})

	// Initialize the process manager for external instances. An unrecognized
	// inst.Backend value here means genuinely corrupted/unexpected data —
	// log it loudly and skip wrapping this discovered session rather than
	// registering an Instance with no process manager.
	pm, err := procbackend.NewProcessManager(context.Background(), domain.BackendTmux, proccontract.ProcessManagerOptions{Backend: inst.Backend})
	if err != nil {
		log.Error("failed to construct process manager for external session", "tmux_session", discovered.Metadata.TmuxSession, "title", title, "err", err)
		return
	}
	inst.SetProcessManager(pm)

	// UNIFIED ARCHITECTURE: Attach to the existing tmux session so external sessions
	// use the same streaming/resize infrastructure as regular sessions.
	// This enables GetPTYReader() to work, which is required for WebSocket streaming.
	tmuxSession := tmux.NewTmuxSessionFromExisting(discovered.Metadata.TmuxSession)
	if err := tmuxSession.AttachToExisting(); err != nil {
		log.Error("failed to attach to tmux session for external session", "tmux_session", discovered.Metadata.TmuxSession, "title", title, "err", err)
		// Continue without PTY attachment - session will still be visible but streaming won't work
		// The streamExternalTerminal fallback can still handle it via capture-pane polling
	} else {
		// Successfully attached - set the tmux session on the instance
		// This also sets inst.started = true, enabling GetPTYReader()
		inst.SetTmuxSession(tmuxSession)
		log.Info("attached to tmux session for unified streaming of external session", "tmux_session", discovered.Metadata.TmuxSession, "title", title)
	}

	instance.FinishInstanceConstruction(inst)

	// Register the session
	e.sessionsMu.Lock()
	e.sessions[discovered.SocketPath] = inst
	e.sessionsMu.Unlock()

	log.Info("discovered external claude session", "title", title, "socket", discovered.SocketPath, "cwd", discovered.Metadata.Cwd, "tmux", discovered.Metadata.TmuxSession)

	// Notify all registered callbacks
	for _, callback := range e.onSessionAddedCallbacks {
		callback(inst)
	}
}

// handleRemovedSession removes an Instance when the mux session disconnects.
func (e *ExternalSessionDiscovery) handleRemovedSession(discovered *mux.DiscoveredSession) {
	e.sessionsMu.Lock()
	inst, exists := e.sessions[discovered.SocketPath]
	if exists {
		delete(e.sessions, discovered.SocketPath)
	}
	e.sessionsMu.Unlock()

	if exists {
		log.Info("external session disconnected", "title", inst.Title)

		// Notify all registered callbacks
		for _, callback := range e.onSessionRemovedCallbacks {
			callback(inst)
		}
	}
}

// generateExternalTitle creates a display title for an external session.
// Includes PID to ensure uniqueness when multiple sessions run in the same directory.
func generateExternalTitle(meta *mux.SessionMetadata) string {
	// Use the directory name as the primary identifier
	dirName := filepath.Base(meta.Cwd)
	if dirName == "" || dirName == "." || dirName == "/" {
		dirName = "External"
	}

	// Include PID to differentiate multiple sessions in the same directory
	pid := meta.PID

	// Add command info if not claude
	if meta.Command != "claude" && !isClaudeCommand(meta.Command) {
		return fmt.Sprintf("%s (%s #%d)", dirName, filepath.Base(meta.Command), pid)
	}

	return fmt.Sprintf("%s (External #%d)", dirName, pid)
}

// guessSourceTerminal attempts to identify the source terminal from environment.
func guessSourceTerminal(meta *mux.SessionMetadata) string {
	// Check for common terminal indicators in environment
	if termProgram, ok := meta.Env["TERM_PROGRAM"]; ok {
		switch termProgram {
		case "iTerm.app":
			return "iTerm"
		case "vscode":
			return "VS Code"
		case "Apple_Terminal":
			return "Terminal.app"
		}
	}

	// Check for IDE-specific environment variables
	if _, ok := meta.Env["IDEA_INITIAL_DIRECTORY"]; ok {
		return "IntelliJ"
	}
	if _, ok := meta.Env["VSCODE_INJECTION"]; ok {
		return "VS Code"
	}

	// Check TERM variable
	if term, ok := meta.Env["TERM"]; ok {
		if term == "xterm-256color" {
			return "Terminal"
		}
	}

	return "Unknown"
}

// isClaudeCommand checks if a command is Claude-related.
func isClaudeCommand(cmd string) bool {
	base := filepath.Base(cmd)
	return base == "claude" || base == "claude-code"
}

// retryWithDelay calls fn up to maxAttempts times with a fixed delay between attempts.
// If fn returns a "connection refused" error on the first attempt, it returns
// immediately without retrying (stale socket — no point retrying).
func retryWithDelay(maxAttempts int, delay time.Duration, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		lastErr = fn()
		if lastErr == nil {
			return nil
		}
		// Stale socket (ECONNREFUSED): skip retries immediately.
		if isConnectionRefused(lastErr) {
			return lastErr
		}
		if attempt < maxAttempts-1 {
			log.Info("retryWithDelay: attempt failed, retrying", "attempt", attempt+1, "max", maxAttempts, "err", lastErr, "delay", delay)
			time.Sleep(delay)
		}
	}
	return lastErr
}

// isConnectionRefused returns true if err indicates a refused or non-existent socket.
// These errors are permanent (stale socket) and should not be retried.
func isConnectionRefused(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "no such socket")
}

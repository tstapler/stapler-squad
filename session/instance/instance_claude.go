package instance

// instance_claude.go contains Claude session management methods for Instance:
// history file detection, UUID extraction, and conversation reattachment.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
	"github.com/tstapler/stapler-squad/session/programkind"
)

// recoverFromStaleResume clears the stale conversation UUID and restarts the session
// fresh (without --resume) so it does not loop forever on the same bad UUID.
// Safe to call from a goroutine; its Start is serialized by the actor mailbox on a LiveInstance.
func (i *Instance) recoverFromStaleResume() {
	// An archived session is deliberately retired; a stale --resume on its way
	// out is not a reason to spawn a brand-new (un-resumed) conversation
	// (ADR-001, superseded-rework-session-retirement); its program may exit on
	// its own while the archive is in progress.
	if i.IsArchived() || i.IsDeleted() {
		log.Info("stale --resume uuid on an archived or deleted session; not restarting", "session", i.Title)
		return
	}

	if mc := i.moveStart.Load(); mc != nil {
		i.applyMoveFallback(mc)
	}

	log.Info("stale --resume uuid detected, clearing and restarting fresh", "session", i.Title)
	log.ForSession(i.Title).Info("stale --resume uuid detected, clearing conversation state and restarting fresh")

	// Remove the UUID so the next Start does not inject --resume.
	i.ClearConversationState()

	// Reset state machine so Start(false) can proceed from Stopped.
	i.RecoverFromStopped()

	if err := i.Start(false); err != nil {
		log.Error("stale-resume auto-recovery failed", "session", i.Title, "err", err)
		log.ForSession(i.Title).Error("stale-resume auto-recovery failed", "err", err)
		return
	}

	log.Info("auto-recovered from stale --resume uuid", "session", i.Title)
	log.ForSession(i.Title).Info("auto-recovered from stale --resume uuid, session restarted fresh")
}

// handleClaudeSessionReattachment attempts to re-attach to stored Claude Code session.
// It decides on a copy of the session data, so no lock is held across its I/O.
func (i *Instance) handleClaudeSessionReattachment() error {
	stored := i.GetClaudeSession()
	if stored == nil {
		log.Info("no claude code session data stored", "session", i.Title)
		return nil
	}

	// Check if auto-reattachment is enabled
	if !stored.Settings.AutoReattach {
		log.Info("auto-reattachment disabled", "session", i.Title)
		return nil
	}

	// Check if session is too old (based on timeout settings)
	timeoutMinutes := stored.Settings.SessionTimeoutMinutes
	if timeoutMinutes > 0 {
		timeout := time.Duration(timeoutMinutes) * time.Minute
		if time.Since(stored.LastAttached) > timeout {
			log.Info("claude code session has timed out, skipping re-attachment", "session", i.Title, "elapsed", time.Since(stored.LastAttached))
			return nil
		}
	}

	// Initialize Claude session manager
	sessionManager := claudeproc.NewClaudeSessionManager()

	// Try to find and attach to the stored session
	if stored.ConversationUUID != "" {
		log.Info("attempting to re-attach to claude code session", "session", i.Title, "uuid", stored.ConversationUUID)

		// Verify the session still exists
		session, err := sessionManager.GetSessionByID(stored.ConversationUUID)
		if err != nil {
			if stored.Settings.CreateNewOnMissing {
				log.Info("stored claude session not found, will create new session", "session", i.Title)
				return i.createNewClaudeSession()
			}
			return fmt.Errorf("stored Claude session '%s' not found: %w", stored.ConversationUUID, err)
		}

		// Attempt to attach to the existing session
		if err := sessionManager.AttachToSession(session.ID); err != nil {
			return fmt.Errorf("failed to attach to Claude session '%s': %w", session.ID, err)
		}

		// Update last attached timestamp
		i.WithClaudeSession(func(d *domain.ClaudeSessionData) { d.LastAttached = time.Now() })
		log.Info("successfully re-attached to claude code session", "session_id", session.ID)
	} else {
		// No specific session ID stored, try to find matching sessions by project
		if i.gitManager.HasWorktree() {
			return i.findAndAttachToProjectSession(sessionManager)
		}
	}

	return nil
}

// createNewClaudeSession creates a new Claude Code session for this instance.
func (i *Instance) createNewClaudeSession() error {
	log.Info("creating new claude code session", "session", i.Title)

	// TODO: Implement actual Claude Code session creation
	// This would typically involve:
	// 1. Launching Claude Code with the project directory
	// 2. Waiting for session initialization
	// 3. Capturing the new session ID

	// For now, create placeholder session data
	// sessionManager := NewClaudeSessionManager() // TODO: Use this when implementing actual Claude session creation

	// Generate a placeholder session ID (in practice, this would come from Claude Code)
	newSessionID := fmt.Sprintf("session_%s_%d", i.Title, time.Now().Unix())

	newSession := claudeproc.ClaudeSession{
		ID:             newSessionID,
		ConversationID: "",
		ProjectName:    i.Title,
		LastActive:     time.Now(),
		WorkingDir:     i.GetWorkingDirectory(),
		IsActive:       true,
	}

	// Update the instance's Claude session data
	i.WithClaudeSession(func(d *domain.ClaudeSessionData) {
		*d = domain.ClaudeSessionData{
			ConversationUUID: newSession.ID,
			SquadSessionID:   newSession.ConversationID,
			ProjectName:      newSession.ProjectName,
			LastAttached:     time.Now(),
			Settings:         d.Settings, // Preserve existing settings
			Metadata: map[string]string{
				"working_dir": newSession.WorkingDir,
				"created_at":  time.Now().Format(time.RFC3339),
			},
		}
	})

	log.Info("created new claude code session", "session_id", newSessionID, "session", i.Title)

	return nil
}

// findAndAttachToProjectSession finds Claude sessions matching this instance's project.
func (i *Instance) findAndAttachToProjectSession(sessionManager *claudeproc.ClaudeSessionManager) error {
	projectPath := i.GetWorkingDirectory()
	if projectPath == "" {
		return fmt.Errorf("no working directory available for project matching")
	}

	// Find sessions that match this project
	matchingSessions, err := sessionManager.FindSessionByProject(projectPath)
	if err != nil {
		return fmt.Errorf("failed to find matching Claude sessions: %w", err)
	}

	if len(matchingSessions) == 0 {
		if stored := i.GetClaudeSession(); stored != nil && stored.Settings.CreateNewOnMissing {
			log.Info("no matching claude sessions found for project, creating new session", "path", projectPath)
			return i.createNewClaudeSession()
		}
		return fmt.Errorf("no matching Claude sessions found for project '%s'", projectPath)
	}

	// Use the most recently active session
	var selectedSession claudeproc.ClaudeSession
	for _, session := range matchingSessions {
		if selectedSession.ID == "" || session.LastActive.After(selectedSession.LastActive) {
			selectedSession = session
		}
	}

	// Attach to the selected session
	if err := sessionManager.AttachToSession(selectedSession.ID); err != nil {
		return fmt.Errorf("failed to attach to Claude session '%s': %w", selectedSession.ID, err)
	}

	// Update the instance's Claude session data
	i.WithClaudeSession(func(d *domain.ClaudeSessionData) {
		d.ConversationUUID = selectedSession.ID
		d.SquadSessionID = selectedSession.ConversationID
		d.ProjectName = selectedSession.ProjectName
		d.LastAttached = time.Now()
		if d.Metadata == nil {
			d.Metadata = make(map[string]string)
		}
		d.Metadata["working_dir"] = selectedSession.WorkingDir
	})

	log.Info("successfully attached to claude code session for project", "session_id", selectedSession.ID, "path", projectPath)

	return nil
}

// SupportsTranscript reports whether this instance's program ever gets a
// Claude conversation transcript linked (only the claude binary does).
func (i *Instance) SupportsTranscript() bool {
	return programkind.IsClaude(i.Snapshot().Program)
}

// TryExtractConversationUUID attempts to detect the Claude conversation UUID.
// It first tries inspecting the open files of the live tmux pane process (via
// HistoryFileDetector.Detect); if that is unavailable (tmux dead, e.g. a cold
// restore), it falls back to DetectByPath, which scans
// ~/.claude/projects/<encoded-path>/ for the newest conversation JSONL without
// requiring a live process. The DetectByPath fallback is the expected path on
// cold restore — it is not a degraded case despite the fast path being tried
// first.
//
// Does not require or assume any caller-held lock: record's conversation
// functions take their own.
func (i *Instance) TryExtractConversationUUID() {
	// Skip if we already have a conversation UUID.
	if i.HasClaudeSession() || i.IsRemote() {
		return
	}

	detector := i.historyDetector
	if detector == nil {
		detector = claudeproc.NewHistoryFileDetectorWithRealInspector()
	}
	var info *claudeproc.HistoryFileInfo

	// Fast path: inspect open files of the live tmux pane process.
	if i.pm().IsAlive() {
		pid, err := i.pm().GetPanePID()
		if err != nil {
			log.Debug("tryextractconversationuuid: could not get pane pid", "session", i.Title, "err", err)
		} else {
			info, err = detector.Detect(pid)
			if err != nil {
				log.Warn("tryextractconversationuuid: detect error", "session", i.Title, "pid", pid, "err", err)
			}
		}
	}

	// Fallback: scan the project directory by path (works after reboot / tmux kill).
	// Use the effective root dir (worktree path for worktree sessions) so we look in
	// the right ~/.claude/projects/ subdirectory, not the base repository path.
	if info == nil {
		effectivePath := i.GetEffectiveRootDir()
		if effectivePath == "" {
			return
		}
		var err error
		info, err = i.detectAdoptableByPath(detector, effectivePath)
		if err != nil {
			log.Warn("tryextractconversationuuid: path-based detect error", "session", i.Title, "err", err)
		}
		if info != nil {
			log.Info("tryextractconversationuuid: found conversation via path fallback", "session", i.Title)
		}
	}

	if info == nil {
		log.Debug("tryextractconversationuuid: no jsonl file found", "session", i.Title)
		return
	}

	title := record.CommitConversation(&i.rec, info.ConversationUUID, info.HistoryFilePath)
	log.ForSession(title).Info("uuid assigned via tryextractconversationuuid", "uuid", info.ConversationUUID, "path", info.HistoryFilePath)
}

// RunWithResume spawns a new claude subprocess using --resume <uuid> and -p <message>,
// waits for completion, and returns the result text. Updates ConversationUUID on success.
func (i *Instance) RunWithResume(ctx context.Context, message string) (string, error) {
	uuid := i.GetClaudeConversationUUID()
	if uuid == "" {
		return "", fmt.Errorf("no conversation UUID: session has no stored session_id")
	}

	// Extract binary path from Program field (may include flags — take first word).
	claudePath := i.Program
	if claudePath == "" {
		claudePath = "claude"
	}
	if idx := strings.IndexByte(claudePath, ' '); idx >= 0 {
		claudePath = claudePath[:idx]
	}

	cmd := safeexec.CommandContext(ctx, claudePath, "-p", "--resume", uuid, "--output-format", "json", message)
	cmd.Dir = i.GetEffectiveRootDir()
	// Resume is a claude-CLI conversation; the selector may only keep it on a
	// backend that declares Resume (claude, or consolette via ANTHROPIC_BASE_URL).
	if env, err := headless.ResumeEnv(headless.FeatureKeyInstanceResume); err != nil {
		return "", err
	} else if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}

	out, runErr := cmd.Output()
	output := string(out)

	result := claudeproc.ParseJSONField(output, "result")

	// Update UUID in case it changed (fires save callback).
	if newUUID := claudeproc.ParseClaudeSessionID(output); newUUID != "" && newUUID != uuid {
		i.SetClaudeConversationUUID(newUUID)
	}

	if runErr != nil {
		if result != "" {
			return result, nil
		}
		return "", fmt.Errorf("claude subprocess error: %w", runErr)
	}
	return result, nil
}

// SetLiveHistoryInfo is SetHistoryInfo for a running process's report; see record.SetLiveHistoryInfo.
func (i *Instance) SetLiveHistoryInfo(conversationUUID, historyFilePath string, processStarted time.Time) {
	if record.SetLiveHistoryInfo(&i.rec, conversationUUID, historyFilePath, processStarted) {
		log.ForSession(i.Title).Info("conversation uuid set", "uuid", conversationUUID, "history", historyFilePath)
	}
}

// SetHistoryInfo updates the conversation UUID and history file path; see record.SetHistoryInfo.
// A no-op when both are already set.
func (i *Instance) SetHistoryInfo(conversationUUID, historyFilePath string) {
	if record.SetHistoryInfo(&i.rec, conversationUUID, historyFilePath) {
		log.ForSession(i.Title).Info("conversation uuid set", "uuid", conversationUUID, "history", historyFilePath)
	}
}

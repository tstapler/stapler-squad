package instance

import (
	"context"
	"errors"
	"time"
	"unicode"
)

// Title validation constants
const (
	MinTitleLength = 1
	MaxTitleLength = 32
)

// Title validation errors
var (
	ErrInvalidTitleLength = errors.New("title must be 1-32 characters")
	ErrInvalidTitleChars  = errors.New("title contains invalid characters")
	ErrDuplicateTitle     = errors.New("a session with this title already exists")
	ErrCannotRestart      = errors.New("session cannot be restarted in current state")
	ErrPauseNotPermitted  = errors.New("session does not permit pause")
	ErrResumeNotPermitted = errors.New("session does not permit resume")
	// ErrDirtyStateUnknown means the worktree's uncommitted-changes check failed, so
	// pause/stop kept the worktree rather than risk deleting uncommitted work.
	ErrDirtyStateUnknown = errors.New("cannot determine whether the worktree has uncommitted changes; keeping it to avoid data loss")
	// ErrWorktreeDirty means Destroy kept the worktree because it holds uncommitted
	// changes. Only ForceDestroy discards them.
	ErrWorktreeDirty = errors.New("worktree has uncommitted changes; keeping it (force to discard)")
)

// isValidTitle validates that a title contains only allowed characters:
// alphanumeric, spaces, dashes, and underscores
func isValidTitle(title string) bool {
	for _, r := range title {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// InitialPromptRepository is the minimal persistence interface for recording when
// Instance.InitialPrompt was actually sent. It is implemented by EntRepository;
// pass nil to disable persistence (e.g., tests).
type InitialPromptRepository interface {
	// UpdateInitialPromptSentAt sets the initial_prompt_sent_at field for a session.
	UpdateInitialPromptSentAt(ctx context.Context, title string, t time.Time) error
}

// RestartState holds the state needed to restart a session
type RestartState struct {
	// Working directory to restore
	WorkingDir string
	// Claude session ID for --resume flag
	ClaudeSessionID string
	// Environment variables to restore
	Environment map[string]string
	// Original command/program
	Program string
	// AutoYes flag
	AutoYes bool
	// Original prompt
	Prompt string
}

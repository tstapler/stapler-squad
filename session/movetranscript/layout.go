// Package movetranscript snapshots a Claude conversation transcript on the source
// of a session move and places it on the target where `claude --resume` will find
// it. It also holds the CLI version compare, the lazy resume self-test and the
// deadline-bounded handoff-summary gate. The target computes every destination
// path; nothing in a bundle names one. Pure leaf: no session, server or network.
package movetranscript

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// Errors for locating, snapshotting and placing a transcript.
var (
	ErrInvalidConversationID = errors.New("movetranscript: invalid conversation id")
	ErrDestIsSymlink         = errors.New("movetranscript: destination is a symlink")
	ErrDestExists            = errors.New("movetranscript: destination exists")
	ErrTranscriptDiverged    = errors.New("movetranscript: existing transcript is not a prefix of the incoming one")
	ErrTranscriptMissing     = errors.New("movetranscript: transcript not found")
	ErrTranscriptNotStable   = errors.New("movetranscript: transcript changed while snapshotting")
	ErrOrigExists            = errors.New("movetranscript: .orig copy already exists")
	ErrBadSidecarName        = errors.New("movetranscript: bad sidecar name")
	ErrSidecarTooLarge       = errors.New("movetranscript: sidecar over cap")
)

var conversationIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidateConversationID accepts only a canonical lower-case UUID, so an id can
// never carry a path separator.
func ValidateConversationID(id string) error {
	if !conversationIDPattern.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrInvalidConversationID, id)
	}
	return nil
}

// ProjectDirName encodes an absolute path the way Claude names its per-project
// directory: every non-alphanumeric byte becomes '-'. A test pins it against
// claudeproc.ClaudeProjectDirName, which this leaf cannot import.
func ProjectDirName(projectPath string) string {
	out := make([]byte, len(projectPath))
	for i := 0; i < len(projectPath); i++ {
		c := projectPath[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			out[i] = c
		} else {
			out[i] = '-'
		}
	}
	return string(out)
}

// Layout is the location of a Claude config home (normally ~/.claude).
type Layout struct {
	ClaudeHome string
}

// ProjectDir is the directory holding the transcripts of one working directory.
func (l Layout) ProjectDir(worktree string) string {
	return filepath.Join(l.ClaudeHome, "projects", ProjectDirName(worktree))
}

// TranscriptPath is where `claude --resume id` run in worktree looks for the file.
func (l Layout) TranscriptPath(worktree, id string) (string, error) {
	if err := ValidateConversationID(id); err != nil {
		return "", err
	}
	return filepath.Join(l.ProjectDir(worktree), id+".jsonl"), nil
}

// SidecarDir is the optional per-conversation directory beside the transcript.
func (l Layout) SidecarDir(worktree, id string) (string, error) {
	if err := ValidateConversationID(id); err != nil {
		return "", err
	}
	return filepath.Join(l.ProjectDir(worktree), id), nil
}

// Locate returns the transcript path when a regular file (not a symlink) exists.
func (l Layout) Locate(worktree, id string) (string, error) {
	p, err := l.TranscriptPath(worktree, id)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", ErrTranscriptMissing, p)
		}
		return "", fmt.Errorf("movetranscript: stat transcript: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: not a regular file", ErrTranscriptMissing)
	}
	return p, nil
}

package retrypolicy

import (
	"fmt"
	"strings"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudeproc"
)

// PromptSource is what a continuation prompt is built from. Each value is read only when the
// prompt needs it.
type PromptSource interface {
	Title() string
	HistoryFilePath() string
	InitialPrompt() string
	RetryAttempt() int
}

// buildRetryContinuationPrompt builds the continuation prompt for an
// automated or manual retry: the existing JSONL-derived (or
// InitialPrompt-fallback) continuation text, prefixed with "Previous attempt
// failed due to {reason}." (AC3) plus a one-line worktree-integrity hint —
// not a detection mechanism, just surfacing the possibility to whoever reads
// the resumed session (research/pitfalls.md §4).
func BuildRetryContinuationPrompt(src PromptSource, reason string) string {
	base := BuildContinuationPrompt(src)
	if base == "Your previous session exited unexpectedly. Please continue from where you left off." &&
		src.InitialPrompt() != "" {
		if sanitized := CleanDriverPromptText(src.InitialPrompt()); sanitized != "" {
			base = sanitized
		}
	}
	if reason == "" {
		return base
	}
	attempt := src.RetryAttempt()
	prefix := fmt.Sprintf(
		"Previous attempt failed due to %s. (This is retry attempt %d; if this failure looks identical to the last one, the worktree itself may be the problem.) ",
		reason, attempt,
	)
	return prefix + base
}

// cleanDriverPromptText drops NUL bytes (tmux drops them unpredictably) and
// surrounding whitespace. Empty means "fall back to driverInitialPrompt".
func CleanDriverPromptText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
}

// buildContinuationPrompt reads the last N messages from the session's JSONL
// conversation log and produces a brief prompt summarizing the last assistant
// turn. Falls back to a generic prompt if the log is unavailable.
func BuildContinuationPrompt(src PromptSource) string {
	histPath := src.HistoryFilePath()
	if histPath == "" {
		return "Your previous session exited unexpectedly. Please continue from where you left off."
	}

	msgs, err := claudeproc.ReadLastNMessagesFromFile(histPath, driverContinuationMaxMessages)
	if err != nil || len(msgs) == 0 {
		log.Warn("SessionDriver: could not read conversation history for continuation prompt",
			"session", src.Title(), "path", histPath, "err", err,
		)
		return "Your previous session exited unexpectedly. Please continue from where you left off."
	}

	// Find the last assistant message.
	// BLOCK-3 fix: ClaudeConversationMessage has a Role field (not Type).
	// Content is already a plain string after extractMsgContent processing — no
	// extractMsgText helper needed or available.
	var lastAssistant string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			lastAssistant = msgs[i].Content
			break
		}
	}

	if lastAssistant == "" {
		return "Your previous session exited unexpectedly. Please continue from where you left off."
	}

	if len(lastAssistant) > DriverContinuationMaxChars {
		lastAssistant = lastAssistant[:DriverContinuationMaxChars] + "..."
	}

	return "Your session restarted after an unexpected exit. Your last message was:\n---\n" +
		lastAssistant + "\n---\nPlease continue from where you left off. " +
		"Do not re-introduce yourself or repeat completed work."
}

// Continuation prompt constants.
const driverContinuationMaxMessages = 10

const DriverContinuationMaxChars = 500

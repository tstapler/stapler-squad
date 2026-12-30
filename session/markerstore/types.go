package markerstore

import (
	"context"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// FlowMarkerKind names a family of server-decided flow markers. Only server
// code sets it (EntRepository.RecordFlowMarker); it is never parsed from text.
type FlowMarkerKind string

const (
	FlowMarkerPRFixOutcome FlowMarkerKind = "pr_fix_outcome"
	FlowMarkerPRFixTrigger FlowMarkerKind = "pr_fix_trigger"
	// FlowMarkerPRFixPrompt is one delivered PR-fix prompt; values are unique so
	// the limiter never merges two, and their count enforces the re-prompt cap.
	FlowMarkerPRFixPrompt FlowMarkerKind = "pr_fix_prompt"
	// FlowMarkerManualNudge is a user-originated intervention on a backlog
	// session; written only by RPC handlers a human drives, never by automation.
	FlowMarkerManualNudge FlowMarkerKind = "manual_nudge"
)

// Manual-nudge values (the intervention type).
const (
	ManualNudgeWrite            = "write"
	ManualNudgeRestart          = "restart"
	ManualNudgeStatusTransition = "status_transition"
)

// PR-fix outcome values.
const (
	PRFixOutcomeSteered       = "steered"
	PRFixOutcomeRespawned     = "respawned"
	PRFixOutcomeSkippedActive = "skipped_active"
)

// PRFixPromptResetPrefix marks a FlowMarkerPRFixPrompt value recording that the
// PR recovered: prompts before it no longer count against the cap.
const PRFixPromptResetPrefix = "recovered|"

// PromptCapContext starts every prompt-cap line of a steer_failed context.
const PromptCapContext = "PR-fix prompt cap reached"

// CommentPromptCapContext starts the steer_failed context of a spent comment
// cap. A healthy PR does not resolve that row.
const CommentPromptCapContext = PromptCapContext + " for comments"

// SplitPromptCaps returns a steer_failed context's comment-cap line and its other
// cap line, "" when absent. One row holds both, a line each.
func SplitPromptCaps(stuckContext string) (comments, other string) {
	for _, line := range strings.Split(stuckContext, "\n") {
		switch {
		case strings.HasPrefix(line, CommentPromptCapContext):
			comments = line
		case strings.HasPrefix(line, PromptCapContext):
			other = line
		}
	}
	return comments, other
}

// JoinPromptCaps is SplitPromptCaps's inverse. The comment line leads, so the
// context still starts with CommentPromptCapContext.
func JoinPromptCaps(comments, other string) string {
	return strings.Trim(comments+"\n"+other, "\n")
}

type commentPromptKey struct{}

type commentPrompt struct {
	authors  []string
	latestAt time.Time
}

// WithCommentPrompt marks ctx's PR-fix prompt as driven only by new PR comments
// from authors, the newest at latestAt. Such prompts are capped per author, and a
// healthy PR does not refund them: a PR is healthy between two comments.
func WithCommentPrompt(ctx context.Context, authors []string, latestAt time.Time) context.Context {
	clean := make([]string, 0, len(authors))
	for _, a := range authors {
		clean = append(clean, cleanLogin(a))
	}
	if len(clean) == 0 {
		clean = []string{"unknown"}
	}
	authors = clean
	return context.WithValue(ctx, commentPromptKey{}, commentPrompt{authors, latestAt})
}

// cleanLogin keeps only GitHub login characters ("[bot]" included): the name is
// untrusted and is written into marker values and the line-based stuck context.
func cleanLogin(login string) string {
	if login == "" {
		return "unknown"
	}
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '[' || r == ']' || (r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r))) {
			return r
		}
		return '_'
	}, login)
}

// CommentPromptAuthors is nil unless the prompt is comment-only.
func CommentPromptAuthors(ctx context.Context) []string {
	p, _ := ctx.Value(commentPromptKey{}).(commentPrompt)
	return p.authors
}

// CommentPromptLatestAt is the newest comment behind a comment-only prompt.
func CommentPromptLatestAt(ctx context.Context) time.Time {
	p, _ := ctx.Value(commentPromptKey{}).(commentPrompt)
	return p.latestAt
}

// PR-fix trigger values.
const (
	PRFixTriggerCI       = "ci"
	PRFixTriggerConflict = "conflict"
	PRFixTriggerReview   = "review"
	PRFixTriggerFeedback = "feedback"
	PRFixTriggerMixed    = "mixed"
	// PRFixTriggerClosed marks the closed-without-merge branch, which has no
	// trigger flags by design, so it must not inflate the unknown counter.
	PRFixTriggerClosed  = "closed"
	PRFixTriggerUnknown = "unknown"
)

// FlowMarkerData is one stored marker row.
type FlowMarkerData struct {
	ItemID    string
	Kind      FlowMarkerKind
	Value     string
	PRNumber  int
	CreatedAt time.Time
}

// ClassifyPRFixTrigger maps the poller's decision flags to a trigger value.
// It is total: exactly one flag names that cause, two or more are mixed, and
// no flag (e.g. the closed-PR branch) is unknown.
func ClassifyPRFixTrigger(ci, conflict, blockingReview, feedback bool) string {
	flags := 0
	for _, f := range [...]bool{ci, conflict, blockingReview, feedback} {
		if f {
			flags++
		}
	}
	switch {
	case flags >= 2:
		return PRFixTriggerMixed
	case ci:
		return PRFixTriggerCI
	case conflict:
		return PRFixTriggerConflict
	case blockingReview:
		return PRFixTriggerReview
	case feedback:
		return PRFixTriggerFeedback
	default:
		return PRFixTriggerUnknown
	}
}

// prFixTriggerUnknownCount counts trigger decisions classified unknown.
var prFixTriggerUnknownCount atomic.Int64

// PRFixTriggerUnknownCount returns how many trigger decisions classified as unknown.
func PRFixTriggerUnknownCount() int64 { return prFixTriggerUnknownCount.Load() }

// NotePRFixTriggerUnknown counts one trigger decision classified unknown.
func NotePRFixTriggerUnknown() { prFixTriggerUnknownCount.Add(1) }

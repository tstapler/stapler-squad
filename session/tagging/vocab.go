// Package tagging holds a session's tag vocabulary, the tag list and its limits, and the rules
// for applying classifier and LLM results to a session's tags. It has no lock: the owner
// calls it with its own mutex held. It imports neither session/instance nor the record layer.
package tagging

import "slices"

// Session tag constants for backlog-spawned sessions.
const (
	TagBacklogWork     = "backlog:work"
	TagBacklogRevision = "backlog:revision"
	TagBacklogReview   = "backlog:review"
)

// UnclassifiedTag is the sentinel tag applied by the (Phase 4) LLM-fallback poller when
// classification fails, times out, or returns an out-of-vocabulary result. Unclassified is
// never suppressible: it is removed automatically the moment any other tag is present
// (State.DropUnclassified), not via user removal.
const UnclassifiedTag = "Unclassified"

// LlmSentinelRuleID is the provenance value used for LLM-applied tags (Phase 4's
// SessionTagClassificationPoller) — there is no per-rule TaggingRule.ID for the LLM step,
// so this sentinel drives the same retraction/suppression bookkeeping tag-by-tag.
const LlmSentinelRuleID = "llm"

// reservedTags mark a session as run by the server's own pipelines (backlog work,
// revision, review, triage and diagnose). Behaviour such as answering its prompts
// without an operator follows from them, so only server-side creation paths may set them.
var reservedTags = []string{TagBacklogWork, TagBacklogRevision, TagBacklogReview, "backlog:triage", "backlog:diagnose"}

// IsReservedTag reports whether tag is reserved for server-side creation paths.
func IsReservedTag(tag string) bool { return slices.Contains(reservedTags, tag) }

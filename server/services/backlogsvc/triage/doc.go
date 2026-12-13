// Package triage holds the backlog handlers that run headless LLM calls: triage and
// its acceptance-criteria gate, re-review, chat and intent parsing, and the stage
// program routing. BacklogService embeds them; they never import it.
package triage

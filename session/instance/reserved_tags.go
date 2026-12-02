package instance

import (
	"context"
	"fmt"
	"slices"
)

// reservedTags mark a session as run by the server's own pipelines (backlog work,
// revision, review, triage and diagnose). Behaviour such as answering its prompts
// without an operator follows from them, so only server-side creation paths may set them.
var reservedTags = []string{TagBacklogWork, TagBacklogRevision, TagBacklogReview, "backlog:triage", "backlog:diagnose"}

// IsReservedTag reports whether tag is reserved for server-side creation paths.
func IsReservedTag(tag string) bool { return slices.Contains(reservedTags, tag) }

type serverOriginKey struct{}

// WithServerOrigin marks ctx as belonging to a server-side creation path (the workflow
// scheduler), which may set reserved tags and a workflow id on a new session.
func WithServerOrigin(ctx context.Context) context.Context {
	return context.WithValue(ctx, serverOriginKey{}, true)
}

// IsServerOrigin reports whether ctx came through WithServerOrigin.
func IsServerOrigin(ctx context.Context) bool {
	ok, _ := ctx.Value(serverOriginKey{}).(bool)
	return ok
}

// RejectReservedCreation returns an error when a client-originated create request carries
// a reserved tag or a workflow id.
func RejectReservedCreation(ctx context.Context, tags []string, workflowID string) error {
	if IsServerOrigin(ctx) {
		return nil
	}
	if workflowID != "" {
		return fmt.Errorf("workflow_id is reserved for server-side session creation")
	}
	for _, t := range tags {
		if IsReservedTag(t) {
			return fmt.Errorf("tag %q is reserved for server-side session creation", t)
		}
	}
	return nil
}

// MergeClientTags returns the tags to set when a client replaces the session's tags with
// requested. Reserved tags are the server's: asking for one the session lacks, or dropping
// one it has, is an error naming the tag.
func (i *Instance) MergeClientTags(requested []string) ([]string, error) {
	held := i.GetTags()
	for _, t := range requested {
		if IsReservedTag(t) && !slices.Contains(held, t) {
			return nil, fmt.Errorf("tag %q is reserved for server-side session creation", t)
		}
	}
	for _, t := range held {
		if IsReservedTag(t) && !slices.Contains(requested, t) {
			return nil, fmt.Errorf("tag %q is set by the server and cannot be removed", t)
		}
	}
	return slices.Clone(requested), nil
}

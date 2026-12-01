package mcpkit

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/instance"
)

// IdentityUnverifiedMessage is the error copy for a caller without a verified
// session credential. It must not tell the agent to set STAPLER_SESSION_UUID:
// the identity comes from a per-session proof file, not the environment.
const IdentityUnverifiedMessage = "this session has no verified credential for stapler-squad; relaunch the session to receive one"

const sessionUUIDHeader = "X-Stapler-Session-UUID"

type verifiedSessionUUIDKey struct{}

// WithVerifiedSessionUUID marks id as a caller identity whose proof verified.
// Only the HTTP identity middleware may call it (ADR-007 rule 0).
func WithVerifiedSessionUUID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, verifiedSessionUUIDKey{}, id)
}

// VerifiedCallerSessionUUID returns the caller's session UUID only when its
// proof verified. Tools that grant authority by identity use this, never the
// unverified callerSessionUUID, which is a client claim.
func VerifiedCallerSessionUUID(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(verifiedSessionUUIDKey{}).(string)
	return v, ok && v != ""
}

// ProofVerifier checks a proof value against the session it claims to be for.
type ProofVerifier func(sessionUUID, proof string) bool

// NewIdentityMiddleware wraps next so the context carries the caller identity:
// the claimed X-Stapler-Session-UUID always as the unverified WithSessionUUID
// (unchanged for pre-existing tools), and additionally as the verified
// identity only when X-Stapler-Session-Proof verifies for that UUID and
// sessionExists reports a live session (a proof outlives a deleted session,
// so liveness is checked separately). A nil verifier verifies nothing.
func NewIdentityMiddleware(next http.Handler, verify ProofVerifier, sessionExists func(sessionUUID string) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get(sessionUUIDHeader); id != "" {
			ctx := WithSessionUUID(r.Context(), id)
			if proof := r.Header.Get(instance.MCPProofHeader); proof != "" && verify != nil && verify(id, proof) &&
				sessionExists != nil && sessionExists(id) {
				ctx = WithVerifiedSessionUUID(ctx, id)
			}
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

// SessionHasMCPProof reports whether the session has a proof file; the value
// is never read or returned.
func SessionHasMCPProof(sessionUUID string) bool {
	dir, err := config.GetConfigDir()
	return err == nil && instance.MCPProofFilePresent(dir, sessionUUID)
}

type sessionUUIDKey struct{}

// WithSessionUUID injects a session UUID into the context.
func WithSessionUUID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionUUIDKey{}, id)
}

// SessionUUIDFromContext extracts the session UUID from the context.
func SessionUUIDFromContext(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(sessionUUIDKey{}).(string)
	return v, ok && v != ""
}

// CallerSessionUUID returns the session UUID from context, or an MCP error if
// absent. Use this for tools whose write actually depends on the caller's
// session identity — e.g. verifying the calling session is linked to a
// backlog item with a specific role (report_duplicate, request_review,
// submit_review_verdict, report_progress, report_pr_created,
// submit_triage_result). Hard-failing here is correct: those tools have no
// meaningful behavior without a real session to check against.
func CallerSessionUUID(ctx context.Context) (string, error) {
	uuid, ok := SessionUUIDFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("STAPLER_SESSION_UUID not set — this tool must be called from a session spawned by Stapler Squad")
	}
	return uuid, nil
}

// ManualCallerSentinel is the audit identity of a caller with no session UUID.
const ManualCallerSentinel = "manual"

// CallerSessionUUIDForAudit returns the session UUID from context, or the
// ManualCallerSentinel if absent — never an error. Use this for tools that only
// reference the caller's session for an audit-trail log line and have no
// session-scoped invariant to enforce (create_backlog_item,
// import_github_issue: CreateBacklogItem takes no session parameter and
// creates no session/item link). Unlike CallerSessionUUID, a manual/external
// MCP client (e.g. `claude mcp add` from a plain terminal, with no
// STAPLER_SESSION_UUID set) is a legitimate caller for these tools and must
// not be rejected just because there's no session identity to log.
func CallerSessionUUIDForAudit(ctx context.Context) string {
	if uuid, ok := SessionUUIDFromContext(ctx); ok {
		return uuid
	}
	return ManualCallerSentinel
}

// uuidRe validates UUID format (8-4-4-4-12 hex with dashes).
var uuidRe = regexp.MustCompile(`^[0-9a-f-]{36}$`)

func ValidateUUID(id string) error {
	if !uuidRe.MatchString(strings.ToLower(id)) {
		return fmt.Errorf("invalid UUID format: %q", id)
	}
	return nil
}

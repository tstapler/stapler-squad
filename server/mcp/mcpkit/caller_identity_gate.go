package mcpkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Typed result codes of the wake and peer-help tools (plan Story 4.5). They
// are lowercase so an agent can switch on them; the older tools' uppercase
// codes are unchanged.
const (
	CodeIdentityUnverified   = "identity_unverified"
	CodeFlagOff              = "flag_off"
	CodeCapExceeded          = "cap_exceeded"
	CodeUnavailable          = "unavailable"
	CodeNoReconcilePredicate = "no_reconcile_predicate"
	CodeRejected             = "rejected"
	CodeForbidden            = "FORBIDDEN"
)

// CallerRole is what a verified session is for, as far as tool access goes.
type CallerRole string

const (
	RoleWork     CallerRole = "work"
	RoleTriage   CallerRole = "triage"
	RoleReview   CallerRole = "review"
	RoleDiagnose CallerRole = "diagnose"
	// RoleUnknown is a failed role lookup; it is on no allowlist, so the gate fails closed.
	RoleUnknown CallerRole = "unknown"
)

// Tool names of the identity-gated surface.
const (
	ToolScheduleWake = "schedule_wake"
	ToolListWakes    = "list_wakes"
	ToolCancelWake   = "cancel_wake"
	ToolRequestHelp  = "request_help"
	ToolAnswerHelp   = "answer_help"

	ToolRequestOwnerAction = "request_owner_action"
	// ToolReportPRCreated writes a PR onto a backlog item, so it is identity-gated
	// even though it is a backlog tool (a forged UUID could record a PR on another
	// session's item).
	ToolReportPRCreated = "report_pr_created"
	ToolAskOwner        = "ask_owner"
)

// identityGatedTools is the role allowlist of ADR-007 rule 2: work sessions
// use all of them; the hidden roles, which already have bespoke reporting
// tools, may only ask for help and list their wakes. A change here needs an ADR
// amendment, and every tool that grants authority by identity must have a row.
var identityGatedTools = map[string][]CallerRole{
	ToolScheduleWake: {RoleWork},
	ToolListWakes:    {RoleWork, RoleTriage, RoleReview, RoleDiagnose},
	ToolCancelWake:   {RoleWork},
	ToolRequestHelp:  {RoleWork, RoleTriage, RoleReview, RoleDiagnose},
	ToolAnswerHelp:   {RoleWork},

	ToolRequestOwnerAction: {RoleWork},
	// Work sessions only; the handler still checks the caller's link to the item.
	ToolReportPRCreated: {RoleWork},
	// Triage asks its owner-only criteria up front; the handler checks the item link.
	ToolAskOwner: {RoleWork, RoleTriage},
}

// RoleOfItemSession maps a backlog ItemSession role to a callerRole; a session
// with no link, or any role not listed, is a work session.
func RoleOfItemSession(role string) CallerRole {
	switch role {
	case instance.SessionRoleTriage:
		return RoleTriage
	case instance.SessionRoleReview:
		return RoleReview
	case instance.SessionRoleDiagnose:
		return RoleDiagnose
	default:
		return RoleWork
	}
}

// CallerRoleLookup resolves a verified session's role.
type CallerRoleLookup func(ctx context.Context, sessionUUID string) CallerRole

// CallerIdentityGate wraps tools that grant authority by identity.
type CallerIdentityGate struct {
	RoleOf  CallerRoleLookup
	Metrics *wakes.Metrics
}

// identityHandler is a tool body that runs only for a verified, allowed caller.
type identityHandler func(ctx context.Context, caller string, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)

// WithCallerIdentityGate wraps handler so it runs only when the request carries
// a verified session identity (ADR-007 rule 0) whose role is on tool's
// allowlist. An unverified claim, however plausible, gets `identity_unverified`
// and the handler never runs, so nothing is written. The caller is passed in;
// handlers must never read a session id from their arguments.
func WithCallerIdentityGate(g *CallerIdentityGate, tool string, handler identityHandler) mcpserver.ToolHandlerFunc {
	allowed, ok := identityGatedTools[tool]
	if !ok {
		panic(fmt.Sprintf("withCallerIdentityGate: %q has no row in identityGatedTools", tool))
	}
	return withCallerIdentityGateRoles(g, tool, allowed, handler)
}

// withCallerIdentityGateRoles is withCallerIdentityGate with the allowed roles
// passed at registration, so a new tool needs no row in identityGatedTools.
func withCallerIdentityGateRoles(g *CallerIdentityGate, tool string, allowed []CallerRole, handler identityHandler) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		caller, verified := VerifiedCallerSessionUUID(ctx)
		if !verified {
			g.Metrics.Inc(wakes.MetricIdentityUnverified, tool)
			return TypedErrorResult(CodeIdentityUnverified, "", IdentityUnverifiedMessage, "Relaunch this session; the credential is issued at launch."), nil
		}
		role := g.RoleOf(ctx, caller)
		if !slices.Contains(allowed, role) {
			g.Metrics.Inc(wakes.MetricCallerGateDenied, tool, string(role))
			return ErrResult(ErrPermissionDenied, fmt.Sprintf("%s is not available to a %s session", tool, role), ""), nil
		}
		return handler(ctx, caller, req)
	}
}

// TypedError is an MCPError with the machine-readable detail the typed codes carry.
type TypedError struct {
	MCPError
	Reason string `json:"reason,omitempty"`
	Limit  string `json:"limit,omitempty"`
}

type typedErrorEnvelope struct {
	Success bool       `json:"success"`
	Error   TypedError `json:"error"`
}

// TypedErrorResult renders a typed failure; reason names the sub-case
// (rejected: peer_archived) and is empty when the code says it all.
func TypedErrorResult(code, reason, message, remediation string) *mcpgo.CallToolResult {
	return RawTypedError(TypedError{MCPError: MCPError{Code: code, Message: message, Remediation: remediation}, Reason: reason})
}

func RawTypedError(e TypedError) *mcpgo.CallToolResult {
	b, err := json.Marshal(typedErrorEnvelope{Error: e})
	if err != nil {
		return ErrResult(ErrInternalError, fmt.Sprintf("marshal error: %v", err), "")
	}
	return mcpgo.NewToolResultText(string(b))
}

// RoleLookupFrom resolves a role from a backlog-link read. Only "no link" means
// a work session; any other error yields roleUnknown, which no tool allows.
func RoleLookupFrom(get func(ctx context.Context, sessionUUID string) (backlogdto.ItemSessionSummary, error)) CallerRoleLookup {
	return func(ctx context.Context, sessionUUID string) CallerRole {
		link, err := get(ctx, sessionUUID)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return RoleWork
		case err != nil:
			return RoleUnknown
		}
		return RoleOfItemSession(link.Role)
	}
}

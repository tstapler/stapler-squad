package approvals

import (
	"context"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
)

// HookClassifier is the classify-only service used by PreToolUse IPC. It does
// not perform PermissionRequest-only secret/live-session enrichment, checks
// domains from cache only, and never creates a pending approval.
type HookClassifier struct {
	policy       classifier.Classifier
	analytics    ClassificationRecorder
	contextCache *HookContextCache
	deduper      *HookDeduper
	replier      HookReplier
	domains      *domainage.DomainAgeChecker
	sessions     liveSessionFinder
}

// SetHookReplier lets the classifier answer AskUserQuestion hooks from stored
// answers (ADR-005 rung 1). Call it before serving.
func (h *HookClassifier) SetHookReplier(r HookReplier) { h.replier = r }

// SetDomainChecker makes a command naming a new or not yet checked domain return
// "ask" instead of allowing or deferring, in interactive sessions only (see
// interactiveSession). Call it before serving.
func (h *HookClassifier) SetDomainChecker(d *domainage.DomainAgeChecker, sessions liveSessionFinder) {
	h.domains, h.sessions = d, sessions
}

// HasDomainChecker lets the composition root's wiring be tested.
func (h *HookClassifier) HasDomainChecker() bool { return h.domains != nil && h.sessions != nil }

// askForDomain replaces any non-deny result when the domain check objects. The
// "ask" raises a permission prompt, where the PermissionRequest handler repeats the
// check with time to wait for the lookup. A variable in a host is never read from the
// environment: such a host, and any command the extractor cannot read, is unverified.
func (h *HookClassifier) askForDomain(request hookipc.ClassificationEnvelope, result classifier.ClassificationResult) (classifier.ClassificationResult, bool) {
	command, _ := request.Payload.ToolInput["command"].(string)
	if h.domains == nil || command == "" || result.Decision == classifier.AutoDeny ||
		!interactiveSession(h.sessions, request.Context.Env[SessionUUIDEnv]) {
		return result, false
	}
	if escalation, ask := cachedDomainEscalation(h.domains, command); ask {
		return escalation, true
	}
	return result, false
}

// SessionUUIDEnv is the variable a hook sends to name the Stapler Squad session
// it runs in; it is the only context an AskUserQuestion hook needs.
const SessionUUIDEnv = "STAPLER_SESSION_UUID"

func NewHookClassifier(policy classifier.Classifier, analytics ClassificationRecorder) *HookClassifier {
	service := &HookClassifier{
		policy:    policy,
		analytics: analytics,
		deduper:   NewHookDeduper(),
	}
	if policy != nil {
		service.contextCache = NewHookContextCache(policy.BuildContext)
	}
	return service
}

func (h *HookClassifier) Classify(ctx context.Context, request hookipc.ClassificationEnvelope) (hookipc.ClassificationReply, error) {
	if h == nil {
		return (&HookClassifier{}).classify(request)
	}
	stable := request.Payload.ToolUseID != ""
	return h.deduper.Do(ctx, request.RequestID, stable, func() (hookipc.ClassificationReply, error) {
		return h.classify(request)
	})
}

func (h *HookClassifier) classify(request hookipc.ClassificationEnvelope) (hookipc.ClassificationReply, error) {
	reply := hookipc.ClassificationReply{
		ProtocolVersion:     request.ProtocolVersion,
		InstanceFingerprint: request.InstanceFingerprint,
		RequestID:           request.RequestID,
		Source:              hookipc.DecisionSourcePrimary,
	}
	if h != nil && strings.EqualFold(request.Payload.ToolName, "AskUserQuestion") && h.replier != nil {
		if out := h.replier.Reply(context.Background(), request.Context.Env[SessionUUIDEnv], request.Payload.ToolInput); out != nil {
			reply.Output, reply.Source = out, hookipc.DecisionSourcePrimary
			return reply, nil
		}
	}
	if h == nil || h.policy == nil || strings.EqualFold(request.Payload.ToolName, "AskUserQuestion") {
		reply.Source = hookipc.DecisionSourceDefer
		return reply, nil
	}

	started := time.Now()
	classificationContext := h.contextCache.Get(request.Payload.Cwd)
	classificationContext.Cwd = request.Payload.Cwd
	classificationContext.Env = commandEnvironment(request)
	result := h.policy.Classify(request.Payload, classificationContext)
	reply.Output = preToolUseOutput(result, request.Payload.PermissionMode)
	if escalation, ask := h.askForDomain(request, result); ask {
		result = escalation
		reply.Output = &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "ask",
			PermissionDecisionReason: escalation.Reason,
		}}
	}
	if reply.Output == nil {
		reply.Source = hookipc.DecisionSourceDefer
	}
	if h.analytics != nil {
		source := request.Payload.Source
		if source == "" {
			source = "claude"
		}
		h.analytics.RecordFromResult(request.Payload, result, request.Payload.SessionID, "", time.Since(started).Milliseconds(), source)
	}
	return reply, nil
}

// commandEnvironment is the environment rules see. The session UUID is sent to
// identify the caller, so it is left out unless the command refers to it.
func commandEnvironment(request hookipc.ClassificationEnvelope) map[string]string {
	env := cloneEnvironment(request.Context.Env)
	if command, _ := request.Payload.ToolInput["command"].(string); !strings.Contains(command, SessionUUIDEnv) {
		delete(env, SessionUUIDEnv)
	}
	if len(env) == 0 {
		return nil
	}
	return env
}

func cloneEnvironment(environment map[string]string) map[string]string {
	if len(environment) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(environment))
	for name, value := range environment {
		cloned[name] = value
	}
	return cloned
}

func preToolUseOutput(result classifier.ClassificationResult, permissionMode string) *hookipc.HookOutput {
	switch result.Decision {
	case classifier.AutoAllow:
		reason := result.Reason
		if result.RuleName != "" {
			reason = result.RuleName + ": " + reason
		}
		return &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "allow",
			PermissionDecisionReason: reason,
		}}
	case classifier.AutoDeny:
		reason := result.Reason
		if result.Alternative != "" {
			reason += " " + result.Alternative
		}
		return &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "deny",
			PermissionDecisionReason: reason,
		}}
	case classifier.Escalate:
		// Saying nothing would let a native allow rule or bypassPermissions run the call.
		if result.RuleID != classifier.RuleIDPolicyInput {
			return nil
		}
		decision, reason := classifier.PolicyHoldDecision(permissionMode, result.Reason)
		return &hookipc.HookOutput{HookSpecificOutput: hookipc.HookSpecificOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       decision,
			PermissionDecisionReason: reason,
		}}
	default:
		return nil
	}
}

// HookReplier answers an AskUserQuestion PreToolUse hook, or returns nil so the
// native dialog stays. sessionUUID is the Stapler Squad session the hook runs in.
type HookReplier interface {
	Reply(ctx context.Context, sessionUUID string, toolInput map[string]interface{}) *hookipc.HookOutput
}

// ClassificationRecorder records one classification decision for analytics.
type ClassificationRecorder interface {
	RecordFromResult(payload classifier.PermissionRequestPayload, result classifier.ClassificationResult, sessionID, approvalID string, durationMs int64, source string)
}

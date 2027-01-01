package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Capability is one class of action.
type Capability string

const (
	CapObserve       Capability = "observe"        // lists, status, metadata
	CapRead          Capability = "read"           // terminal output, files, history, redacted config
	CapOperate       Capability = "operate"        // pause, resume, stop, restart, rename, tag
	CapSteer         Capability = "steer"          // typed input into a session
	CapLaunch        Capability = "launch"         // create a session, run a workflow
	CapAutomate      Capability = "automate"       // define workflows, triggers, wakes
	CapTrack         Capability = "track"          // backlog and guidance writes
	CapDecideDeny    Capability = "decide.deny"    // deny, cancel, interrupt
	CapDecideAllow   Capability = "decide.allow"   // approve, answer a dialog, waive, override
	CapPolicyTighten Capability = "policy.tighten" // add deny or escalate rules
	CapPolicyLoosen  Capability = "policy.loosen"  // allow rules, protections off, hooks, programs
	CapPublish       Capability = "publish"        // merge, push, post outside
	CapDestroy       Capability = "destroy"        // delete session, item, history, worktree
	CapSecure        Capability = "secure"         // credentials, remotes, auth and gate modes
	CapAdmin         Capability = "admin"          // update, server restart, hook install, debug
	CapHookDeliver   Capability = "hook.deliver"   // a session's own hook receivers
)

// DialogState says whether the session being typed into is showing a permission dialog. The zero
// value is treated as showing one.
type DialogState int

const (
	DialogUnknown DialogState = iota
	DialogNone
	DialogPending
)

// PublishKind says what a publish does.
type PublishKind int

const (
	PublishUnknown PublishKind = iota
	PublishPush
	PublishMergeGreen // merge with passing checks
	PublishMerge      // merge without passing checks
	PublishPost       // post to an outside service
)

// Resource is what the action applies to. Leave a field zero when it does not apply.
type Resource struct {
	Session string // target session id
	Item    string // target backlog item id
	// Level is the target session's level, or the level a launch or definition would have.
	Level   Level
	Dialog  DialogState // read for CapSteer
	Publish PublishKind // read for CapPublish
}

// Reason says why a decision denied. It is empty for an allow.
type Reason string

const (
	ReasonUnknownCapability Reason = "unknown capability"
	ReasonAnonymous         Reason = "caller is not identified"
	ReasonNotGranted        Reason = "capability is not granted to this caller"
	ReasonNoTarget          Reason = "resource does not name a target"
	ReasonNotOwn            Reason = "resource belongs to another session or item"
	ReasonLevel             Reason = "level exceeds the caller's level or is unknown"
	ReasonPublishKind       Reason = "this kind of publish is not granted"
	ReasonNoPrincipal       Reason = "no principal in context"
)

// Decision is the result of Decide.
type Decision struct {
	Allowed bool
	Reason  Reason
}

// rule returns "" to allow.
type rule func(Principal, Resource) Reason

func always(Principal, Resource) Reason { return "" }

func never(Principal, Resource) Reason { return ReasonNotGranted }

// withinLevel allows a target no higher than the caller.
func withinLevel(p Principal, r Resource) Reason {
	if r.Level == LevelUnknown || r.Level > p.level {
		return ReasonLevel
	}
	return ""
}

// ownOrWithinLevel allows the caller's own session, or another no higher than the caller.
func ownOrWithinLevel(p Principal, r Resource) Reason {
	switch r.Session {
	case "":
		return ReasonNoTarget
	case p.ownSession():
		return ""
	}
	return withinLevel(p, r)
}

// childWithinLevel allows creating or redefining something of the caller's own, up to its level.
func childWithinLevel(p Principal, r Resource) Reason {
	if r.Session != "" && r.Session != p.ownSession() {
		return ReasonNotOwn
	}
	return withinLevel(p, r)
}

// ownTarget requires every session or item the resource names to be the caller's.
func ownTarget(p Principal, r Resource) Reason {
	if r.Session == "" && r.Item == "" {
		return ReasonNoTarget
	}
	if (r.Session != "" && r.Session != p.ownSession()) || (r.Item != "" && r.Item != p.item) {
		return ReasonNotOwn
	}
	return ""
}

func ownItem(p Principal, r Resource) Reason {
	if r.Item == "" {
		return ReasonNoTarget
	}
	return ownTarget(p, r)
}

func ownPublish(p Principal, r Resource) Reason {
	if reason := ownItem(p, r); reason != "" {
		return reason
	}
	if r.Publish != PublishPush && r.Publish != PublishMergeGreen {
		return ReasonPublishKind
	}
	return ""
}

// agentRules lists every capability. Owners and operators hold all of them except
// CapHookDeliver; runs are held to these rules within what their role declares.
var agentRules = map[Capability]rule{
	CapObserve:       always,
	CapRead:          always,
	CapOperate:       ownOrWithinLevel,
	CapSteer:         ownOrWithinLevel,
	CapLaunch:        childWithinLevel,
	CapAutomate:      childWithinLevel,
	CapTrack:         ownItem,
	CapDecideDeny:    ownTarget,
	CapDecideAllow:   never,
	CapPolicyTighten: always,
	CapPolicyLoosen:  never,
	CapPublish:       ownPublish,
	CapDestroy:       ownTarget,
	CapSecure:        never,
	CapAdmin:         never,
	CapHookDeliver:   never,
}

// integrationRules holds each integration's grants; anything absent is denied.
var integrationRules = map[Integration]map[Capability]rule{
	IntegrationSlack:   {CapDecideDeny: always, CapDecideAllow: always},
	IntegrationWebhook: {CapLaunch: withinLevel},
	IntegrationJules:   {CapTrack: ownItem},
	// A peer launch may name the session it moves or activates.
	IntegrationPeer: {CapObserve: always, CapLaunch: withinLevel},
}

// Decide reports whether p may use c on r. Typing into a session (CapSteer) also needs
// CapDecideAllow unless r.Dialog is DialogNone, since the input could answer a dialog.
func Decide(p Principal, c Capability, r Resource) Decision {
	reason := decide(p, c, r)
	if reason == "" && c == CapSteer && r.Dialog != DialogNone {
		reason = decide(p, CapDecideAllow, r)
	}
	return Decision{Allowed: reason == "", Reason: reason}
}

func decide(p Principal, c Capability, r Resource) Reason {
	agentRule, known := agentRules[c]
	if !known {
		return ReasonUnknownCapability
	}
	switch p.kind {
	case KindOwner, KindOperator:
		if c == CapHookDeliver {
			return ReasonNotGranted
		}
		return ""
	case KindAgent:
		return agentRule(p, r)
	case KindRun:
		if !slices.Contains(p.granted, c) {
			return ReasonNotGranted
		}
		return agentRule(p, r)
	case KindSystem:
		return systemRule(p, c, r)
	case KindHook:
		if c != CapHookDeliver {
			return ReasonNotGranted
		}
		return ownTarget(p, r)
	case KindIntegration:
		if granted, ok := integrationRules[Integration(p.id)][c]; ok {
			return granted(p, r)
		}
		return ReasonNotGranted
	default:
		return ReasonAnonymous
	}
}

func systemRule(p Principal, c Capability, r Resource) Reason {
	if !slices.Contains(p.granted, c) {
		return ReasonNotGranted
	}
	switch c {
	case CapPolicyLoosen, CapSecure, CapHookDeliver:
		return ReasonNotGranted
	case CapOperate, CapSteer, CapLaunch, CapAutomate:
		return withinLevel(p, r)
	default:
		return ""
	}
}

// ErrDenied matches every error Require returns.
var ErrDenied = errors.New("authz: denied")

// DeniedError describes a refusal by Require.
type DeniedError struct {
	Kind       Kind
	Capability Capability
	Reason     Reason
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("authz: %s denied %s: %s", e.Kind, e.Capability, e.Reason)
}

// Is makes errors.Is(err, ErrDenied) true.
func (e *DeniedError) Is(target error) bool { return target == ErrDenied }

type principalKey struct{}

// WithPrincipal returns a context carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the principal in ctx. ok is false when there is none.
func FromContext(ctx context.Context) (p Principal, ok bool) {
	p, ok = ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Require returns nil when the principal in ctx may use c on r, and a *DeniedError otherwise,
// including when ctx carries no principal.
func Require(ctx context.Context, c Capability, r Resource) error {
	p, ok := FromContext(ctx)
	if !ok {
		return &DeniedError{Capability: c, Reason: ReasonNoPrincipal}
	}
	if d := Decide(p, c, r); !d.Allowed {
		return &DeniedError{Kind: p.Kind(), Capability: c, Reason: d.Reason}
	}
	return nil
}

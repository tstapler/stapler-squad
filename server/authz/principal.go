// Package authz decides whether a principal may use a capability on a resource. It is pure:
// callers prove identity and describe the resource, and the grants are a table in code.
package authz

import "slices"

// Kind is the class of a caller. The zero value is anonymous.
type Kind int

const (
	KindAnonymous Kind = iota
	KindOwner
	KindOperator
	KindAgent
	KindRun
	KindHook
	KindSystem
	KindIntegration
)

func (k Kind) String() string {
	switch k {
	case KindOwner:
		return "owner"
	case KindOperator:
		return "operator"
	case KindAgent:
		return "agent"
	case KindRun:
		return "run"
	case KindHook:
		return "hook"
	case KindSystem:
		return "system"
	case KindIntegration:
		return "integration"
	default:
		return "anonymous"
	}
}

// Integration names an outside system that has its own grants.
type Integration string

const (
	IntegrationSlack   Integration = "slack"
	IntegrationWebhook Integration = "webhook"
	IntegrationJules   Integration = "jules"
	IntegrationPeer    Integration = "peer"
)

// Level is how much a session may do without asking. Levels are ordered; the zero value is
// unknown and never satisfies a level comparison.
type Level int

const (
	LevelUnknown     Level = iota
	LevelReadOnly          // plan or read-only
	LevelPrompting         // asks before each tool use
	LevelPreApproved       // a pre-approved set runs without asking
	LevelUnprompted        // unprompted or unconstrained
)

func (l Level) valid() bool { return l >= LevelReadOnly && l <= LevelUnprompted }

// Principal is an identified caller. Build one with a constructor; the zero value is anonymous,
// and so is a constructor call that lacks the identifier its kind needs.
type Principal struct {
	kind Kind
	// id is the session, run, component or integration name, according to kind.
	id         string
	item       string
	onBehalfOf *Principal
	level      Level
	granted    []Capability
}

// Owner is a signed-in person.
func Owner() Principal { return Principal{kind: KindOwner} }

// Operator is a caller holding the local API token or a one-time-code session.
func Operator() Principal { return Principal{kind: KindOperator} }

// Anonymous is a caller that proved nothing.
func Anonymous() Principal { return Principal{} }

// Agent is a launched session. item is its linked backlog item, or "".
func Agent(session, item string, level Level) Principal {
	return identified(Principal{kind: KindAgent, id: session, item: item, level: level})
}

// Run is a headless run limited to the capabilities its role declares.
func Run(id, item string, level Level, granted ...Capability) Principal {
	return identified(Principal{kind: KindRun, id: id, item: item, level: level, granted: slices.Clone(granted)})
}

// Hook is the hook receiver credential of one session.
func Hook(session string) Principal {
	return identified(Principal{kind: KindHook, id: session})
}

// System is an in-process component limited to the capabilities it declares. onBehalfOf is who it
// acts for, and is required: pass Owner() for the owner's own definitions. level is the most it may
// launch or drive. Never build one from request data.
func System(component string, onBehalfOf Principal, level Level, granted ...Capability) Principal {
	if onBehalfOf.kind == KindAnonymous {
		return Anonymous()
	}
	return identified(Principal{kind: KindSystem, id: component, onBehalfOf: &onBehalfOf, level: level, granted: slices.Clone(granted)})
}

// External is an integration. item is the backlog item it works on, and level the level the owner
// recorded for it.
func External(name Integration, item string, level Level) Principal {
	return identified(Principal{kind: KindIntegration, id: string(name), item: item, level: level})
}

func identified(p Principal) Principal {
	if p.id == "" {
		return Anonymous()
	}
	return p
}

// Kind returns the class of the caller.
func (p Principal) Kind() Kind { return p.kind }

// ID returns the session, run, component or integration name, or "" for other kinds.
func (p Principal) ID() string { return p.id }

// OnBehalfOf returns who a system component acts for, or anonymous for other kinds.
func (p Principal) OnBehalfOf() Principal {
	if p.onBehalfOf == nil {
		return Anonymous()
	}
	return *p.onBehalfOf
}

// ownSession is the session the principal is, or "" when its id names something else.
func (p Principal) ownSession() string {
	if p.kind == KindAgent || p.kind == KindHook {
		return p.id
	}
	return ""
}

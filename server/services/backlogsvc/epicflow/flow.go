// Package epicflow drives an epic's lifecycle outside its planner: the planner-run registry,
// promotion of validated children, closing a verified epic, re-running its integration check, and
// the periodic sweep that finishes work a restart, a failure or an owner's answer left pending.
// All status writes go through Storage's gated entry points (ADR-007).
package epicflow

import (
	"context"
	"errors"
	"sync"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// ErrDisabled is returned for any epic operation while the epic_items_enabled flag is off.
var ErrDisabled = errors.New("epic items are turned off (feature flag epic_items_enabled)")

// Ports are the operations the owning service supplies. Every field is required.
type Ports struct {
	Enabled           func() bool
	PlannerLive       func(epicID string) bool
	HeadlessAvailable func() bool
	StartPlanner      func(ctx context.Context, epicID string) error
	// Finalize validates the plan a successful planner run left behind.
	Finalize func(ctx context.Context, epicID string, version int)
	// Replan books a re-plan the owner asked for, past the automatic re-plan limit.
	Replan            func(ctx context.Context, epicID, reason string) error
	EscalationPending func(ctx context.Context, epicID string) (bool, error)
	Escalate          func(ctx context.Context, epic *backlogdto.BacklogItemData, kind, question string)
	StopSessions      func(ctx context.Context, itemID string)
	Notify            func(itemID, title, message string)
}

// CredentialFunc issues the MCP configuration a planner run authenticates with, and the
// cleanup that retires it.
type CredentialFunc func(sessionUUID string) (mcpConfig string, cleanup func())

// Flow holds the in-process state of epic lifecycles. Everything that must survive a restart is
// in storage.
type Flow struct {
	storage *session.Storage
	ports   Ports

	sweepMu sync.Mutex

	mu          sync.Mutex
	busy        map[string]int    // epic ID -> planner runs not yet finished
	planners    map[string]string // planner session UUID -> epic ID
	credentials CredentialFunc
}

// New builds a Flow.
func New(storage *session.Storage, ports Ports) *Flow {
	return &Flow{storage: storage, ports: ports, busy: map[string]int{}, planners: map[string]string{}}
}

// SetCredentials wires the source of planner MCP credentials; without it a planner run has no
// verified identity and the MCP tools refuse its writes.
func (f *Flow) SetCredentials(fn CredentialFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.credentials = fn
}

// BeginPlanner is called before a planner run starts. It durably invalidates the epic's plan, so
// no child dispatches until a successful run validates it again and the owner approves it, and
// registers the run. release must be called once the run and its follow-up have finished.
func (f *Flow) BeginPlanner(ctx context.Context, epicID, sessionUUID string) (mcpConfig string, release func(), err error) {
	if !f.ports.Enabled() {
		return "", nil, ErrDisabled
	}
	if err := f.storage.Repo.InvalidateEpicPlan(ctx, epicID); err != nil {
		return "", nil, err
	}
	f.mu.Lock()
	f.busy[epicID]++
	f.planners[sessionUUID] = epicID
	issue := f.credentials
	f.mu.Unlock()

	cleanup := func() {}
	if issue != nil {
		mcpConfig, cleanup = issue(sessionUUID)
	}
	return mcpConfig, sync.OnceFunc(func() {
		f.mu.Lock()
		if f.busy[epicID]--; f.busy[epicID] <= 0 {
			delete(f.busy, epicID)
		}
		delete(f.planners, sessionUUID)
		f.mu.Unlock()
		cleanup()
	}), nil
}

// Busy reports whether a planner run for the epic has not finished yet.
func (f *Flow) Busy(epicID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.busy[epicID] > 0
}

// IsPlannerSession reports whether sessionUUID belongs to a planner run in this process.
func (f *Flow) IsPlannerSession(sessionUUID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.planners[sessionUUID]
	return ok
}

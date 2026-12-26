// Package guidancestore persists guidance requests (agent questions and peer help),
// their delivery state and the pending-request cache. session.EntRepository embeds
// *Repo so existing callers keep their method set.
package guidancestore

import (
	"context"
	"sync/atomic"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
)

// Repo owns the guidance_requests table.
type Repo struct {
	client *ent.Client
	cache  pendingGuidanceCache
	// created runs once per genuinely new agent_mcp row (SetGuidanceCreatedHook).
	created atomic.Pointer[CreatedHook]
	// itemPendingChanged republishes the owning backlog item after its
	// has_pending_guidance_requests flag may have flipped; nil skips the republish.
	itemPendingChanged func(ctx context.Context, item *ent.BacklogItem)
}

// CreatedHook is told about a newly created request the owner should hear about.
type CreatedHook func(ctx context.Context, data *domain.GuidanceRequestData)

// SetGuidanceCreatedHook registers fn for new agent_mcp rows; nil removes it. A
// repeat ask that resolves to an open row does not call it, and hook and peer
// rows are announced by their own pipelines.
func (r *Repo) SetGuidanceCreatedHook(fn CreatedHook) { r.created.Store(&fn) }

// announce runs the created hook for data, or passes it to hold to run later.
func (r *Repo) announce(ctx context.Context, hold func(func()), data *domain.GuidanceRequestData) {
	fn := r.created.Load()
	if fn == nil || *fn == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	run := func() { (*fn)(ctx, data) }
	if hold != nil {
		hold(run)
		return
	}
	run()
}

// New returns a Repo over client, which must already hold the migrated schema.
// Reads of the pending list are uncached until WatchGuidanceWrites is called.
func New(client *ent.Client, itemPendingChanged func(ctx context.Context, item *ent.BacklogItem)) *Repo {
	r := &Repo{client: client, itemPendingChanged: itemPendingChanged}
	r.cache.disabled = true
	return r
}

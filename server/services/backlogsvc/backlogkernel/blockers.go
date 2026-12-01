package backlogkernel

import (
	"context"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogproto"
	"github.com/tstapler/stapler-squad/session"
)

// AttachUnresolvedBlockersTo is the storage-parameterised form shared with the
// Watch stream, whose snapshot/event payloads would otherwise carry an empty
// BlockedBy and make the UI drop its "blocked by" label on every live update.
func AttachUnresolvedBlockersTo(ctx context.Context, storage *session.Storage, items []*sessionv1.BacklogItem) {
	if storage == nil || len(items) == 0 {
		return
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.Id
	}
	blockers, err := storage.UnresolvedBlockersForItems(ctx, ids)
	if err != nil {
		log.ErrorLog().Printf("[attachUnresolvedBlockers] batched blocker lookup failed: %v", err)
		return
	}
	for _, it := range items {
		it.BlockedBy = backlogproto.DependencyRefsToProto(blockers[it.Id])
	}
}

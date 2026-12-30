package access

import (
	"context"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/middleware"
)

// OwnerOnlyApprovalsFlag, default off, reserves allow decisions and loosening of
// protections for the signed-in owner.
const OwnerOnlyApprovalsFlag = "approval_owner_only"

// OwnerOnlyApprovals reads the flag live.
func OwnerOnlyApprovals() bool { return config.LoadConfig().GetFeatureFlag(OwnerOnlyApprovalsFlag) }

// HumanTypedWrite reports whether a pane write made by this request is the owner typing:
// a signed-in browser, or any caller of a listener that needs no sign-in while
// OwnerOnlyApprovals is off. Such a write is not held back by a pending dialog.
func HumanTypedWrite(ctx context.Context) bool {
	return humanTypedWrite(ctx, OwnerOnlyApprovals())
}

func humanTypedWrite(ctx context.Context, ownerOnly bool) bool {
	if middleware.RequireOwner(ctx) == nil {
		return true
	}
	rec, ok := RequestRecordFrom(ctx)
	return ok && rec.AuthMode == AuthModeNone && !ownerOnly
}

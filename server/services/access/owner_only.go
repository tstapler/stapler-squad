package access

import (
	"context"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/middleware"
)

// OwnerOnlyApprovalsFlag, default off, reserves allow decisions and loosening of
// protections for the signed-in owner.
const OwnerOnlyApprovalsFlag = config.FlagApprovalOwnerOnly

// OwnerOnlyApprovals reads the flag live.
func OwnerOnlyApprovals() bool { return config.FlagOn(OwnerOnlyApprovalsFlag) }

// HumanTypedWrite reports whether a pane write made by this request is the owner typing,
// which a pending dialog does not hold back. Only a signed-in browser proves that: on a
// listener without sign-in an agent and the web UI look the same.
func HumanTypedWrite(ctx context.Context) bool {
	return middleware.RequireOwner(ctx) == nil
}

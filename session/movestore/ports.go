package movestore

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/session/ent"
)

// Ports are the collaborators CommitFence calls inside its transaction.
type Ports struct {
	// ArchiveSessionTx persists the archive timestamp on the hub session row inside tx. The hub
	// wires instancestore.ArchiveSessionTx here; this leaf never names that column.
	ArchiveSessionTx func(ctx context.Context, tx *ent.Tx, sessionUUID string, at time.Time) error
}

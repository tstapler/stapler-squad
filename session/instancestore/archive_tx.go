package instancestore

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/session"
)

// ArchiveSessionTx sets archived_at on the session row inside tx, keeping an earlier
// value if the session is already archived. It returns an error wrapping
// domain.ErrNotFound when no session has the uuid. The hub wires it into
// movestore.Ports so the move commit point never names the column itself.
func ArchiveSessionTx(ctx context.Context, tx *ent.Tx, sessionUUID string, at time.Time) error {
	n, err := tx.Session.Update().
		Where(session.UUID(sessionUUID), session.ArchivedAtIsNil()).
		SetArchivedAt(at).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("archive session %s: %w", sessionUUID, err)
	}
	if n > 0 {
		return nil
	}
	exists, err := tx.Session.Query().Where(session.UUID(sessionUUID)).Exist(ctx)
	if err != nil {
		return fmt.Errorf("archive session %s: %w", sessionUUID, err)
	}
	if !exists {
		return fmt.Errorf("archive session %s: %w", sessionUUID, domain.ErrNotFound)
	}
	return nil
}

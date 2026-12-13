package session

import "github.com/tstapler/stapler-squad/session/prset"

// prset reaches Storage through interfaces. SetEditor is only asserted at runtime (a persister
// without it makes the user's PR edits fail with ErrPRPersisterUnavailable), so a method dropped
// from Storage would not break the build without these.
var (
	_ prset.PrSetPersister    = (*Storage)(nil)
	_ prset.PrMirrorPersister = (*Storage)(nil)
	_ prset.SetEditor         = (*Storage)(nil)
)

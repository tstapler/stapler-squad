package backlogkernel

import (
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// BaseCommitStamp describes one ItemSession whose pre-work base commit is being recorded.
type BaseCommitStamp struct {
	Caller  string // log prefix, e.g. "SpawnSessionFromItem"
	Item    *backlogdto.BacklogItemData
	Session backlogdto.ItemSessionSummary
	Dir     string // directory whose HEAD is the base
	// RaisesNotification is set for work sessions, whose base feeds the PR-ownership
	// guard; a failure there is escalated to the operator, not only logged.
	RaisesNotification bool
}

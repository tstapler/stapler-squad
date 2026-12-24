package instance

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
)

// detectAdoptableByPath is DetectByPath minus conversations this instance must
// not take: ones not modified since the last explicit clear, ones owned by
// another live session, and (for a session that never had a conversation) ones
// that began before it was created. Candidates are tried newest-first; returns
// nil, nil when none qualify.
func (i *Instance) detectAdoptableByPath(detector *claudeproc.HistoryFileDetector, path string) (*claudeproc.HistoryFileInfo, error) {
	candidates, err := detector.DetectAllByPath(path)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}

	filter := i.AdoptionFilter(false)
	filter.OwnedByOther = i.conversationOwnershipGuard
	picked := claudeproc.PickAdoptable(candidates, path, filter)
	if picked != nil && detector.IsRunning(picked.ConversationUUID) {
		return nil, nil //nolint:nilnil // another live process is writing it
	}
	return picked, nil
}

// resumedTranscriptMissing reports that the recorded history file no longer exists,
// so resuming it again could only fail. An unrecorded path proves nothing.
func resumedTranscriptMissing(historyFile string) bool {
	if historyFile == "" {
		return false
	}
	_, err := os.Stat(historyFile)
	return errors.Is(err, fs.ErrNotExist)
}

// ClearedConversation returns the conversation the user last cleared, and when.
func (i *Instance) ClearedConversation() (uuid string, at time.Time) {
	return record.ClearedConversation(&i.rec)
}

// AdoptionFilter returns the rules for adopting a path-detected conversation,
// without an ownership check. sharedDir says another session works in the same
// directory, which makes even a worktree non-exclusive.
func (i *Instance) AdoptionFilter(sharedDir bool) claudeproc.AdoptionFilter {
	var notBefore time.Time
	if snap := i.Snapshot(); !snap.EverHadConversationHistory {
		notBefore = snap.CreatedAt
	}

	// A worktree is this session's own directory, so its newest conversation is its own.
	// Any other directory can hold several sessions' conversations: never guess there.
	clearedUUID, clearedAt := record.ClearedConversation(&i.rec)
	return claudeproc.AdoptionFilter{
		SessionTitle: i.Title,
		ClearedAt:    clearedAt,
		ClearedUUID:  clearedUUID,
		NotBefore:    notBefore,
		ExclusiveDir: !sharedDir && i.gitManager.HasWorktree(),
	}
}

package instance

import (
	"time"

	"github.com/tstapler/stapler-squad/session/claudeproc"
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

	i.claudeSessionMu.RLock()
	clearedAt := i.conversationClearedAt
	i.claudeSessionMu.RUnlock()

	var notBefore time.Time
	if snap := i.Snapshot(); !snap.EverHadConversationHistory {
		notBefore = snap.CreatedAt
	}

	// A worktree is this session's own directory, so its newest conversation is its own.
	// Any other directory can hold several sessions' conversations: never guess there.
	return claudeproc.PickAdoptable(candidates, path, claudeproc.AdoptionFilter{
		SessionTitle: i.Title,
		ClearedAt:    clearedAt,
		NotBefore:    notBefore,
		ExclusiveDir: i.gitManager.HasWorktree(),
		OwnedByOther: i.conversationOwnershipGuard,
	}), nil
}

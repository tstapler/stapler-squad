package claudeproc

import (
	"os"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

// AdoptionFilter is the session state PickAdoptable judges candidates against.
type AdoptionFilter struct {
	SessionTitle string
	// ClearedAt, when set, rejects files not modified since the last explicit clear.
	ClearedAt time.Time
	// ClearedUUID is the conversation that clear dropped. Its old process may still append to
	// it, so the modification time alone does not rule it out.
	ClearedUUID string
	// NotBefore, when set, rejects conversations that began earlier.
	NotBefore time.Time
	// ExclusiveDir marks a directory only this session writes, so its newest conversation is its own.
	ExclusiveDir bool
	// OwnedByOther reports a live sibling that holds the conversation; nil skips the check.
	OwnedByOther func(conversationUUID, path string) (ownerUUID string, owned bool)
}

// PickAdoptable returns the conversation in candidates (newest first, all found under path)
// that the session may take, or nil when none qualifies or the choice would be a guess.
func PickAdoptable(candidates []HistoryFileInfo, path string, filter AdoptionFilter) *HistoryFileInfo {
	var eligible *HistoryFileInfo
	for idx := range candidates {
		c := &candidates[idx]
		if c.ConversationUUID == filter.ClearedUUID {
			continue
		}
		if !filter.ClearedAt.IsZero() {
			if st, statErr := os.Stat(c.HistoryFilePath); statErr == nil && !st.ModTime().After(filter.ClearedAt) {
				log.Debug("tryextractconversationuuid: found jsonl predates last explicit clear, skipping recovery",
					"session", filter.SessionTitle, "path", c.HistoryFilePath, "clearedAt", filter.ClearedAt)
				continue
			}
		}
		// Cross-session ownership guard (worktree-envvars-hijack Story 1.4.2): the
		// guard's selfUUID exclusion lets a cold-restoring session re-adopt its own
		// conversation; only a still-live sibling's is refused.
		if filter.OwnedByOther != nil {
			if ownerUUID, owned := filter.OwnedByOther(c.ConversationUUID, path); owned {
				log.Warn("tryextractconversationuuid: conversation UUID owned by another live session, not adopting",
					"session", filter.SessionTitle, "path", path, "owner_uuid", ownerUUID)
				continue
			}
		}
		if !filter.NotBefore.IsZero() {
			if started, ok := JsonlStartTime(c.HistoryFilePath); ok && started.Before(filter.NotBefore) {
				log.Debug("tryextractconversationuuid: skipping conversation that predates session",
					"session", filter.SessionTitle, "conv_uuid", c.ConversationUUID)
				continue
			}
		}
		if filter.ExclusiveDir {
			return c
		}
		if eligible != nil {
			// Debug: the history linker re-asks on every scan of an unlinked session.
			log.Debug("tryextractconversationuuid: several conversations could belong to this session in a shared directory, not guessing",
				"session", filter.SessionTitle, "path", path)
			return nil
		}
		eligible = c
	}
	return eligible
}

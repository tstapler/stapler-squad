package record

// claude.go holds a session's Claude conversation state and every writer of it that takes the
// conversation lock before the instance lock, so that lock order never crosses a package: the
// instance lock nests INSIDE claudeState.mu, never the reverse.

import (
	"maps"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// claudeState is Claude Code conversation-resume state. It is populated regardless of Program:
// history linking and the Antigravity import fill it for other programs too.
type claudeState struct {
	// mu protects session, clearedAt and savedCallback, and the writers of HistoryFilePath. It is
	// separate from the instance lock so that lock is not held across persistence I/O.
	mu sync.RWMutex
	// session is persisted and used to re-attach.
	session *domain.ClaudeSessionData
	// clearedAt records when ClearConversationState last ran, so path-based detection does not
	// resurrect a JSONL predating an explicit "start fresh".
	clearedAt time.Time
	// clearedUUID is the conversation that call dropped.
	clearedUUID string
	// savedCallback fires when a conversation UUID is discovered; the service layer saves on it.
	savedCallback func()
}

// ensure returns the session data, allocating it first when nil. The caller holds c.mu.
func (c *claudeState) ensure() *domain.ClaudeSessionData {
	if c.session == nil {
		c.session = &domain.ClaudeSessionData{}
	}
	return c.session
}

// uuid is the stored conversation UUID, "" when unset. The caller holds c.mu.
func (c *claudeState) uuid() string {
	if c.session == nil {
		return ""
	}
	return c.session.ConversationUUID
}

// ClaudeSessionRef returns r's session data pointer for unsynchronized access: construction and
// load, before the instance is shared, and tests. Everything else uses the methods.
func ClaudeSessionRef(r *Record) **domain.ClaudeSessionData { return &r.core.claude.session }

// GetClaudeSession returns a copy of the Claude session data, nil when there is none.
// Write through WithClaudeSession; a copy cannot race with later writers.
func (r *Record) GetClaudeSession() *domain.ClaudeSessionData {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	if r.core.claude.session == nil {
		return nil
	}
	data := *r.core.claude.session
	data.Metadata = maps.Clone(data.Metadata)
	return &data
}

// SetClaudeSession replaces the Claude session data for this instance.
func (r *Record) SetClaudeSession(sessionData *domain.ClaudeSessionData) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.core.claude.session = sessionData
}

// HasClaudeSession reports whether a conversation UUID is stored.
func (r *Record) HasClaudeSession() bool {
	return r.GetConversationUUID() != ""
}

// GetConversationUUID returns the Claude conversation UUID, or "" if not linked.
func (r *Record) GetConversationUUID() string {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	return r.core.claude.uuid()
}

// GetClaudeConversationUUID returns the stored Claude conversation UUID, empty if none.
func (r *Record) GetClaudeConversationUUID() string {
	return r.GetConversationUUID()
}

// HistoryFile reads HistoryFilePath under the lock every writer of it holds.
func HistoryFile(r *Record) string {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	return r.HistoryFilePath
}

// EverHadHistory reads EverHadConversationHistory under the conversation lock.
func EverHadHistory(r *Record) bool {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	return r.EverHadConversationHistory
}

// ConversationClearedAt returns when ClearConversationState last ran.
func ConversationClearedAt(r *Record) time.Time {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	return r.core.claude.clearedAt
}

// SetConversationClearedAt overrides the last-cleared time; tests use it.
func SetConversationClearedAt(r *Record, at time.Time) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.core.claude.clearedAt = at
}

// relinked forgets the cleared conversation once it is linked again, so that no later save
// or path guess treats the link as cleared. The caller holds c.mu.
func (c *claudeState) relinked() {
	if uuid := c.uuid(); uuid != "" && uuid == c.clearedUUID {
		c.clearedUUID = ""
	}
}

// commit applies set and publishes the snapshot under the instance lock, so it is ordered against
// the legacy direct-lock writers and the actor's snapshot build, and the published snapshot does
// not stay stale until an unrelated mutation. The caller holds claudeState.mu.
func (r *Record) commit(set func(*Record)) *domain.InstanceSnapshot {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	set(r)
	r.core.claude.relinked()
	snap := BuildSnapshot(r)
	r.core.snapshot.Store(snap)
	return snap
}

// ForgetResumeConversation drops the conversation UUID and history path so the next launch
// starts without --resume. Unlike ClearConversationState it keeps
// EverHadConversationHistory and allows the history file to be adopted again.
func ForgetResumeConversation(r *Record) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	if r.core.claude.session == nil {
		return
	}
	r.commit(func(r *Record) {
		r.core.claude.session.ConversationUUID = ""
		r.HistoryFilePath = ""
	})
}

// ClearConversationState removes the stored Claude conversation UUID and history
// file path so that the next Resume starts a fresh conversation rather than
// attempting --resume with a potentially stale or path-mismatched UUID. Also
// resets EverHadConversationHistory: an intentional "start over" here is not
// the unexpected loss session-revive-uuid-loss AC3 signals on.
func (r *Record) ClearConversationState() {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.commit(func(r *Record) {
		if r.core.claude.session != nil {
			if uuid := r.core.claude.session.ConversationUUID; uuid != "" {
				r.core.claude.clearedUUID = uuid
			}
			r.core.claude.session.ConversationUUID = ""
		}
		r.HistoryFilePath = ""
		r.EverHadConversationHistory = false
		r.core.claude.clearedAt = time.Now()
	})
}

// ClearedConversation returns what ClearConversationState last dropped, and when.
func ClearedConversation(r *Record) (uuid string, at time.Time) {
	r.core.claude.mu.RLock()
	defer r.core.claude.mu.RUnlock()
	return r.core.claude.clearedUUID, r.core.claude.clearedAt
}

// RestoreClearedConversation reloads what ClearConversationState dropped before a restart.
func RestoreClearedConversation(r *Record, uuid string, at time.Time) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.core.claude.clearedUUID, r.core.claude.clearedAt = uuid, at
}

// CommitConversation records a detected conversation and its history file and returns the
// published title. It fires no saved callback.
func CommitConversation(r *Record, conversationUUID, historyFilePath string) (title string) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	return r.commit(func(r *Record) {
		r.core.claude.ensure().ConversationUUID = conversationUUID
		r.HistoryFilePath = historyFilePath
		r.EverHadConversationHistory = true
	}).Title
}

// CommitReviveOutcome records how the latest start revived the conversation.
func CommitReviveOutcome(r *Record, outcome domain.ReviveOutcome) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.commit(func(r *Record) { r.LastReviveOutcome = outcome })
}

// SetHistoryInfo updates the conversation UUID and history file path, and reports whether either
// changed. A changed UUID fires the saved callback, outside the lock, so it is persisted at once
// rather than on the next incidental full save: a pane killed before that would otherwise resume
// with no UUID to pass to --resume.
func SetHistoryInfo(r *Record, conversationUUID, historyFilePath string) bool {
	changed, cb := r.setHistoryInfo(conversationUUID, historyFilePath, time.Time{})
	if cb != nil {
		cb()
	}
	return changed
}

// SetLiveHistoryInfo is SetHistoryInfo for what a running process reports: it refuses the cleared
// conversation from a process that started before the clear, atomically with the write.
func SetLiveHistoryInfo(r *Record, conversationUUID, historyFilePath string, processStarted time.Time) bool {
	changed, cb := r.setHistoryInfo(conversationUUID, historyFilePath, processStarted)
	if cb != nil {
		cb()
	}
	return changed
}

// setHistoryInfo writes the pair and returns the callback to fire, nil unless the UUID changed.
// A non-zero processStarted applies SetLiveHistoryInfo's refusal.
func (r *Record) setHistoryInfo(conversationUUID, historyFilePath string, processStarted time.Time) (bool, func()) {
	c := &r.core.claude
	// Fast path under RLock: the history linker calls this on every scan tick and most ticks
	// change nothing, so don't block every reader for that. Re-checked under the exclusive lock.
	c.mu.RLock()
	noop := c.uuid() == conversationUUID && r.HistoryFilePath == historyFilePath
	c.mu.RUnlock()
	if noop {
		return false, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if !processStarted.IsZero() && conversationUUID == c.clearedUUID && !processStarted.After(c.clearedAt) {
		return false, nil
	}
	currentUUID := c.uuid()
	if currentUUID == conversationUUID && r.HistoryFilePath == historyFilePath {
		return false, nil
	}
	r.commit(func(r *Record) {
		c.ensure().ConversationUUID = conversationUUID
		r.HistoryFilePath = historyFilePath
		if conversationUUID != "" {
			r.EverHadConversationHistory = true
		}
	})
	if currentUUID == conversationUUID {
		return true, nil
	}
	return true, c.savedCallback
}

// SetClaudeConversationUUID stores the Claude conversation UUID so it is used
// in subsequent --resume flags. Fires the saved callback if set.
// No-op (including callback) if uuid is unchanged.
func (r *Record) SetClaudeConversationUUID(uuid string) {
	r.updateClaudeSession(func(c *claudeState) bool {
		d := c.ensure()
		if d.ConversationUUID == uuid {
			return false
		}
		d.ConversationUUID = uuid
		return true
	})
}

// RecordPortedClaudeSession stamps the Claude session data after a history port and
// fires the saved callback outside the lock (called by session/historyadapters/history_post_export.go).
func (r *Record) RecordPortedClaudeSession(uuidStr, workspace string) {
	r.updateClaudeSession(func(c *claudeState) bool {
		d := c.ensure()
		d.ConversationUUID = uuidStr
		d.ProjectName = r.Title
		d.LastAttached = time.Now()
		if d.Metadata == nil {
			d.Metadata = make(map[string]string)
		}
		d.Metadata["working_dir"] = workspace
		return true
	})
}

// updateClaudeSession runs update under the conversation lock and, when it reports a change,
// fires the saved callback after releasing it.
func (r *Record) updateClaudeSession(update func(c *claudeState) bool) {
	cb := func() func() {
		r.core.claude.mu.Lock()
		defer r.core.claude.mu.Unlock()
		if !update(&r.core.claude) {
			return nil
		}
		r.core.claude.relinked()
		return r.core.claude.savedCallback
	}()
	if cb != nil {
		cb()
	}
}

// WithClaudeSession runs fn on the Claude session data under the conversation lock,
// allocating it first when nil. History adapters (which stay outside the Instance
// package) use it to stamp a ported conversation UUID without the saved callback
// SetClaudeConversationUUID fires.
func (r *Record) WithClaudeSession(fn func(*domain.ClaudeSessionData)) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	fn(r.core.claude.ensure())
}

// SetClaudeSessionIDSavedCallback registers a callback that fires when a
// claude conversation UUID is discovered. Used by the service layer to trigger
// a storage save.
func (r *Record) SetClaudeSessionIDSavedCallback(fn func()) {
	r.core.claude.mu.Lock()
	defer r.core.claude.mu.Unlock()
	r.core.claude.savedCallback = fn
}

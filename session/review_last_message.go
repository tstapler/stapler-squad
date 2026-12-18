package session

import (
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/queue"
)

// lastMessageMaxRunes caps the raw tail held on a queue item. It is far larger than the ~240 runes the wire
// carries so the adapter redacts the whole tail before keeping its end: a cut that lands after "password:" or
// "Bearer" then sits thousands of runes away from anything shown.
const lastMessageMaxRunes = 8000

// wantsLastMessage reports whether a row's useful text is what the agent last said: the reasons whose
// detector Context is only a pattern label.
func wantsLastMessage(r queue.AttentionReason) bool {
	switch r {
	case queue.ReasonIdle, queue.ReasonIdleTimeout, queue.ReasonTaskComplete, queue.ReasonInputRequired, queue.ReasonWaitingForUser:
		return true
	}
	return false
}

// resolveLastMessage fills item.LastMessage from the Claude transcript tail. It reads once per queue
// episode (a same-reason prior item carries the result forward, found or not), so a steady idle row costs no
// file I/O per poll. Non-Claude programs and sessions without a linked conversation keep "" and the client
// shows the detector status honestly.
func resolveLastMessage(item, prior *queue.ReviewItem, inst *instance.Instance) {
	if !wantsLastMessage(item.Reason) {
		return
	}
	if prior != nil && prior.Reason == item.Reason && prior.LastMessageChecked {
		item.LastMessage, item.LastMessageChecked = prior.LastMessage, true
		return
	}
	item.LastMessageChecked = true
	if !inst.SupportsTranscript() {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	lookupLastMessage(item, home, inst.ActiveDir(), inst.GetClaudeConversationUUID())
}

func lookupLastMessage(item *queue.ReviewItem, home, workspace, conversationUUID string) {
	path := claudeproc.ConversationFilePath(home, workspace, conversationUUID)
	if path == "" {
		item.LastMessageChecked = false // no conversation linked yet: try again on a later poll
		return
	}
	fillLastMessageFromFile(item, path)
}

// transcriptStaleSlack is how far the transcript may trail the session's last terminal activity before it
// is treated as not yet holding this turn (a lagging flush, or a /clear whose new UUID is not linked yet).
const transcriptStaleSlack = 30 * time.Second

// fillLastMessageFromFile reads the transcript tail into item. A transcript that stopped being written well
// before the session's last activity is not trusted: the row shows no message and the lookup is retried on a
// later poll instead of caching the previous turn's text for the whole episode.
func fillLastMessageFromFile(item *queue.ReviewItem, path string) {
	st, err := os.Stat(path)
	if err != nil {
		item.LastMessageChecked = false // the transcript may appear a moment later
		return
	}
	if !item.LastActivity.IsZero() && st.ModTime().Add(transcriptStaleSlack).Before(item.LastActivity) {
		item.LastMessageChecked = false
		return
	}
	item.LastMessage = tailRunes(claudeproc.LastAssistantText(path), lastMessageMaxRunes)
}

// tailRunes keeps the last max runes of s: the end of a message is where the question or the outcome sits.
// A cut drops the leading partial word, so half a secret token never survives to the redactor.
func tailRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	tail := string(r[len(r)-max:])
	if i := strings.IndexFunc(tail, unicode.IsSpace); i >= 0 {
		return tail[i:]
	}
	return tail
}

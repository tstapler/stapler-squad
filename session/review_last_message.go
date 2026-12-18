package session

import (
	"os"
	"strings"
	"unicode"

	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/queue"
)

// lastMessageMaxRunes caps the raw tail held on a queue item; the adapter trims it further for the wire.
const lastMessageMaxRunes = 600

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
	path := claudeproc.ConversationFilePath(home, inst.ActiveDir(), inst.GetClaudeConversationUUID())
	if path == "" {
		item.LastMessageChecked = false // no conversation linked yet: try again on a later poll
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

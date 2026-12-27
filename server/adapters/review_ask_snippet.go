package adapters

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/queue"
)

// askSnippetMaxRunes bounds the one-line ask shown on a dense queue row.
const askSnippetMaxRunes = 160

// lastMessageMaxRunes bounds the agent's last message; longer text keeps its end, where the question or
// outcome is.
const lastMessageMaxRunes = 240

// askSnippet derives the one-line ask for a queue row from data the item already carries, so no
// detector or terminal parsing is involved. Reasons with no real ask text yield "" (clients fall
// back to Context); the pattern label in Context is deliberately not echoed as an ask.
func askSnippet(item *queue.ReviewItem, metadata map[string]string) string {
	var raw string
	switch item.Reason {
	case queue.ReasonApprovalPending:
		raw = firstNonEmpty(metadata["tool_input_command"], metadata["tool_input_file"], metadata["escalation_reason"])
	case queue.ReasonStale:
		raw = item.Context
	case queue.ReasonIdle, queue.ReasonIdleTimeout, queue.ReasonTaskComplete, queue.ReasonInputRequired, queue.ReasonWaitingForUser:
		// Only the agent's own words; the detector Context is a pattern label and stays out.
		// Redact after sanitizing only: the tail is up to thousands of runes, and the redaction rules
		// already span newlines, so a pre-pass catches nothing the post-pass misses.
		clean := secretscan.RedactForModel(oneLine(item.LastMessage))
		return truncateTailRunes(clean, lastMessageMaxRunes)
	}
	// Redact on both sides of sanitizing: a secret hidden by an inserted control rune only becomes
	// contiguous once oneLine strips it.
	clean := secretscan.RedactForModel(oneLine(secretscan.RedactForModel(raw)))
	return truncateRunes(clean, askSnippetMaxRunes)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// oneLine collapses every whitespace run, including newlines, to a single space. Control and format
// runes (ESC, bidi overrides, zero-width) are dropped so the row cannot be visually spoofed, and
// invalid UTF-8 is replaced so the proto string stays marshalable.
func oneLine(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return r
		}
		// Hangul fillers and braille blank render as empty space but are not Cc/Cf.
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x115F || r == 0x1160 || r == 0x3164 || r == 0xFFA0 || r == 0x2800 {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// truncateRunes cuts s to at most max runes on a rune boundary, marking the cut with an ellipsis.
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}

// truncateTailRunes keeps the last max runes of s on a rune boundary, marking the cut with a leading ellipsis.
func truncateTailRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return "…" + strings.TrimLeft(string(r[len(r)-(max-1):]), " ")
}

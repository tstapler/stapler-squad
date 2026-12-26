package claudeproc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// lastAssistantScanBytes caps how much of the transcript tail is read. A turn that ends in a single line
// larger than this (a pasted blob) yields "" rather than stalling the poller goroutine.
const lastAssistantScanBytes = 2 << 20

// noResponseText is the placeholder Claude records when a turn was interrupted before it said anything.
const noResponseText = "No response requested."

// LastAssistantText returns the text of the newest main-thread assistant turn in the JSONL transcript at
// path that has any text, trimmed. Tool-use-only turns, subagent (sidechain) entries and synthetic API-error
// or "No response requested." records are skipped. It returns "" when the file is missing, unreadable or
// holds no such turn. Only the last lastAssistantScanBytes of the file are read.
func LastAssistantText(path string) string {
	f, err := os.Open(path) // #nosec G304 -- path comes from ConversationFilePath, which only admits [A-Za-z0-9-] ids
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	start := max(st.Size()-lastAssistantScanBytes, 0)
	buf := make([]byte, st.Size()-start)
	if n, err := f.ReadAt(buf, start); err != nil && n != len(buf) {
		return ""
	}
	if start > 0 { // the window opens mid-line: drop that partial line
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return ""
		}
		buf = buf[i+1:]
	}
	for len(buf) > 0 {
		i := bytes.LastIndexByte(buf, '\n')
		line := bytes.TrimSpace(buf[i+1:])
		buf = buf[:max(i, 0)]
		if text := mainThreadAssistantText(line); text != "" {
			return text
		}
	}
	return ""
}

func mainThreadAssistantText(line []byte) string {
	var raw ConversationMessage
	if json.Unmarshal(line, &raw) != nil || raw.Type != "assistant" || raw.IsSidechain || raw.IsAPIError {
		return ""
	}
	msg, ok := ExtractMsgContent(raw)
	if !ok || msg.Role != "assistant" {
		return ""
	}
	text := strings.TrimSpace(msg.Content)
	if text == noResponseText {
		return ""
	}
	return text
}

// ConversationFilePath is the transcript path Claude uses for a conversation started in workspace:
// <home>/.claude/projects/<encoded workspace>/<uuid>.jsonl. It returns "" for an empty or non-UUID-shaped id
// (only [A-Za-z0-9-]), so a stored value can never escape the projects directory.
func ConversationFilePath(home, workspace, conversationUUID string) string {
	if home == "" || workspace == "" || conversationUUID == "" {
		return ""
	}
	for i := 0; i < len(conversationUUID); i++ {
		c := conversationUUID[i]
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum && c != '-' {
			return ""
		}
	}
	return filepath.Join(home, ".claude", "projects", ClaudeProjectDirName(workspace), conversationUUID+".jsonl")
}

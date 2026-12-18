package claudeproc

import (
	"path/filepath"
	"strings"
)

// lastAssistantScanMessages bounds how many trailing user/assistant entries are parsed. Tool-result
// entries count too, so a tool-heavy turn still reaches its final text within this window.
const lastAssistantScanMessages = 24

// LastAssistantText returns the text of the newest assistant turn in the JSONL transcript at path that has
// any text (tool-use-only turns are skipped), trimmed. It returns "" when the file is missing, unreadable or
// holds no such turn. Reads run backwards in 64 KiB chunks, so cost tracks the tail, not the file size.
func LastAssistantText(path string) string {
	msgs, err := ReadLastNMessagesFromFile(path, lastAssistantScanMessages)
	if err != nil {
		return ""
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		if text := strings.TrimSpace(msgs[i].Content); text != "" {
			return text
		}
	}
	return ""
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

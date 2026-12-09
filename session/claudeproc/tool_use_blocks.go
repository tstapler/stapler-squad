package claudeproc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"unicode/utf8"
)

// maxToolUseInputBytes and maxToolResultBytes bound the text kept per block so a
// fingerprint over a long window stays cheap.
const (
	maxToolUseInputBytes = 512
	maxToolResultBytes   = 512
	// maxLineBytes drops a single JSONL line larger than this (e.g. an inlined
	// base64 image) rather than buffering it whole.
	maxLineBytes = 4 << 20
)

// ToolUseBlock is one tool call from a conversation file with its paired result.
// Result is empty (and IsError false) when the result has not been written yet.
type ToolUseBlock struct {
	ID        string
	Name      string
	InputJSON string
	Result    string
	IsError   bool
	// InputHash and ResultHash cover the full text, not the truncated copy, so
	// calls that differ only past the truncation point still fingerprint apart.
	InputHash  string
	ResultHash string
	// Pending is true when no tool_result has been written yet.
	Pending bool
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type rawContentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type rawToolEntry struct {
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// ReadLastNToolUseBlocks returns the last n tool_use blocks in the JSONL file at
// path, oldest first, each paired with its tool_result when one exists. It reads
// from the end in 64 KiB chunks and stops once n blocks are collected, so cost
// does not grow with file size. n <= 0 returns nil.
func ReadLastNToolUseBlocks(path string, n int) ([]ToolUseBlock, error) {
	if n <= 0 {
		return nil, nil
	}
	f, err := os.Open(path) // #nosec G304 -- callers pass a conversation file resolved by FindConversationFilePath, never external input
	if err != nil {
		return nil, fmt.Errorf("failed to open conversation file: %w", err)
	}
	defer f.Close() //nolint:errcheck

	stat, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat conversation file: %w", err)
	}

	c := &toolBlockCollector{n: n, results: map[string]toolResult{}}
	if err := c.scanBackwards(f, stat.Size()); err != nil {
		return nil, err
	}
	newestFirst := c.newestFirst

	for i, j := 0, len(newestFirst)-1; i < j; i, j = i+1, j-1 {
		newestFirst[i], newestFirst[j] = newestFirst[j], newestFirst[i]
	}
	return newestFirst, nil
}

type toolResult struct {
	text, hash string
	isError    bool
}

// toolBlockCollector accumulates tool_use blocks while a file is read newest-first.
type toolBlockCollector struct {
	n           int
	results     map[string]toolResult
	newestFirst []ToolUseBlock
}

func (c *toolBlockCollector) full() bool { return len(c.newestFirst) >= c.n }

func (c *toolBlockCollector) handle(line []byte) {
	var entry rawToolEntry
	if json.Unmarshal(line, &entry) != nil {
		return
	}
	var blocks []rawContentBlock
	if json.Unmarshal(entry.Message.Content, &blocks) != nil {
		return
	}
	// Within one entry the last block is the newest.
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		switch b.Type {
		case "tool_result":
			text := resultText(b.Content)
			c.results[b.ToolUseID] = toolResult{text: truncate(text, maxToolResultBytes), hash: hashText(text), isError: b.IsError}
		case "tool_use":
			if c.full() {
				continue
			}
			r, done := c.results[b.ID]
			c.newestFirst = append(c.newestFirst, ToolUseBlock{
				ID:         b.ID,
				Name:       b.Name,
				InputJSON:  truncate(string(b.Input), maxToolUseInputBytes),
				Result:     r.text,
				IsError:    r.isError,
				InputHash:  hashText(string(b.Input)),
				ResultHash: r.hash,
				Pending:    !done,
			})
		}
	}
}

// scanBackwards reads f from the end in 64 KiB chunks, feeding complete lines to
// handle until n blocks are collected.
func (c *toolBlockCollector) scanBackwards(f *os.File, size int64) error {
	const chunkSize = int64(64 * 1024)
	pos := size
	var tail []byte
	oversize := false // the line being accumulated leftwards already exceeded maxLineBytes
	for pos > 0 && !c.full() {
		readLen := chunkSize
		if pos < readLen {
			readLen = pos
		}
		pos -= readLen
		buf := make([]byte, readLen)
		nr, rerr := f.ReadAt(buf, pos)
		if rerr != nil && !isEOFErr(rerr) {
			return fmt.Errorf("error reading conversation file: %w", rerr)
		}
		combined := append(buf[:nr], tail...) //nolint:gocritic
		for !c.full() {
			idx := bytes.LastIndexByte(combined, '\n')
			if idx < 0 {
				tail = combined
				if len(tail) > maxLineBytes {
					tail, oversize = nil, true
				}
				combined = nil
				break
			}
			if line := bytes.TrimSpace(combined[idx+1:]); len(line) > 0 && !oversize && len(line) <= maxLineBytes {
				c.handle(line)
			}
			oversize = false
			combined = combined[:idx]
		}
		if combined != nil {
			tail = combined
		}
	}
	if !c.full() && !oversize && len(bytes.TrimSpace(tail)) > 0 {
		c.handle(bytes.TrimSpace(tail))
	}
	return nil
}

// resultText flattens a tool_result content value, which is either a string or
// an array of {type:"text", text} blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text   string `json:"text"`
		Source struct {
			Data string `json:"data"`
		} `json:"source"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw)
	}
	var out bytes.Buffer
	for _, p := range parts {
		out.WriteString(p.Text)
		if p.Source.Data != "" {
			// Image-only results would otherwise all flatten to "" and fingerprint alike.
			out.WriteString("[image:" + hashText(p.Source.Data) + "]")
		}
	}
	return out.String()
}

// truncate cuts s to at most limit bytes, backing up to a rune boundary so the
// result stays valid UTF-8.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

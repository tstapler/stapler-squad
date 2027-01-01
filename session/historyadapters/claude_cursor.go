package historyadapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/tstapler/stapler-squad/session/canonical"
)

// Bounds of one transcript page.
const (
	DefaultTranscriptPage = 100
	MaxTranscriptPage     = 500
	// A line longer than this is reported as a placeholder instead of being read.
	maxTranscriptLine = 2 << 20
	// A page stops once it has parsed this much, whatever its entry count.
	maxTranscriptPageBytes = 8 << 20
	// A page stops once it has walked this far, so a long run of skipped lines cannot
	// turn one request into a read of the whole file.
	maxTranscriptPageScan = 32 << 20
	transcriptChunk       = 64 << 10
)

// TranscriptDirection says which way a page runs from its cursor.
type TranscriptDirection int

const (
	// TranscriptNewest returns the end of the file; the cursor is ignored.
	TranscriptNewest TranscriptDirection = iota
	// TranscriptOlder returns the entries before the cursor.
	TranscriptOlder
	// TranscriptNewer returns the entries at or after the cursor.
	TranscriptNewer
)

// TranscriptEntry is one conversation line with something to show.
type TranscriptEntry struct {
	// Offset is the byte offset of the line.
	Offset    int64
	UUID      string
	Role      canonical.CanonicalRole
	Timestamp time.Time // zero when the line has none
	Blocks    []canonical.CanonicalBlock
	// Omitted marks a line too large to read; OmittedBytes is its length.
	Omitted      bool
	OmittedBytes int64
}

// TranscriptPage is a run of entries, oldest first. OlderCursor and NewerCursor are
// line boundaries to continue from.
type TranscriptPage struct {
	Entries     []TranscriptEntry
	OlderCursor int64
	NewerCursor int64
	HasOlder    bool
	// HasNewer: complete lines exist at or after NewerCursor.
	HasNewer bool
	// Reset: the cursor is not a line boundary of the file, so the newest page was returned.
	Reset bool
}

// ReadTranscriptPage reads one page of a Claude JSONL transcript without loading the
// file. A last line with no newline yet is left for a later page.
func ReadTranscriptPage(path string, direction TranscriptDirection, cursor int64, limit int) (TranscriptPage, error) {
	file, err := os.Open(path) // #nosec G304 -- the caller passes the session's own linked transcript, never request input
	if err != nil {
		return TranscriptPage{}, fmt.Errorf("open transcript: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return TranscriptPage{}, fmt.Errorf("stat transcript: %w", err)
	}
	if limit <= 0 {
		limit = DefaultTranscriptPage
	}
	c := &pageReader{file: file, size: info.Size(), limit: min(limit, MaxTranscriptPage)}

	reset := false
	if direction != TranscriptNewest {
		boundary, err := c.onLineBoundary(cursor)
		if err != nil {
			return TranscriptPage{}, fmt.Errorf("check transcript cursor: %w", err)
		}
		reset = !boundary
	}
	if reset {
		direction = TranscriptNewest
	}
	var page TranscriptPage
	switch direction {
	case TranscriptNewer:
		page, err = c.forward(cursor)
	case TranscriptOlder:
		page, err = c.backward(cursor)
	default:
		var end int64
		if end, err = c.lastNewline(c.size); err == nil {
			page, err = c.backward(end + 1)
		}
	}
	if err != nil {
		return TranscriptPage{}, fmt.Errorf("read transcript: %w", err)
	}
	last, err := c.lastNewline(c.size)
	if err != nil {
		return TranscriptPage{}, fmt.Errorf("read transcript: %w", err)
	}
	page.HasNewer = last >= page.NewerCursor
	page.Reset = reset
	return page, nil
}

type pageReader struct {
	file  io.ReaderAt
	size  int64
	limit int
	// chunk caches the bytes at [chunkAt, chunkAt+len(chunk)) for newline searches.
	chunk   []byte
	chunkAt int64

	entries []TranscriptEntry
	parsed  int64
}

func (c *pageReader) full(scanned int64) bool {
	return len(c.entries) >= c.limit || c.parsed >= maxTranscriptPageBytes || scanned >= maxTranscriptPageScan
}

// onLineBoundary reports whether a line starts at pos. A file rewritten under the same
// path usually moves its boundaries, which this catches.
func (c *pageReader) onLineBoundary(pos int64) (bool, error) {
	if pos <= 0 || pos > c.size {
		return pos == 0, nil
	}
	var before [1]byte
	if _, err := c.file.ReadAt(before[:], pos-1); err != nil && err != io.EOF {
		return false, err
	}
	return before[0] == '\n', nil
}

// backward collects the lines that end at or before end, newest first.
func (c *pageReader) backward(end int64) (TranscriptPage, error) {
	newer := end
	for from := end; end > 0 && !c.full(from-end); {
		nl, err := c.lastNewline(end - 1)
		if err != nil {
			return TranscriptPage{}, err
		}
		if err := c.add(nl+1, end); err != nil {
			return TranscriptPage{}, err
		}
		end = nl + 1
	}
	slices.Reverse(c.entries)
	return TranscriptPage{Entries: c.entries, OlderCursor: end, NewerCursor: newer, HasOlder: end > 0}, nil
}

// forward collects the complete lines from start on.
func (c *pageReader) forward(start int64) (TranscriptPage, error) {
	pos := start
	for !c.full(pos - start) {
		nl, err := c.nextNewline(pos)
		if err != nil {
			return TranscriptPage{}, err
		}
		if nl < 0 {
			break
		}
		if err := c.add(pos, nl+1); err != nil {
			return TranscriptPage{}, err
		}
		pos = nl + 1
	}
	return TranscriptPage{Entries: c.entries, OlderCursor: start, NewerCursor: pos, HasOlder: start > 0}, nil
}

// add parses the line at [start, end) and keeps it when it has something to show.
func (c *pageReader) add(start, end int64) error {
	length := end - start
	if length > maxTranscriptLine {
		c.entries = append(c.entries, TranscriptEntry{Offset: start, Omitted: true, OmittedBytes: length})
		return nil
	}
	line := make([]byte, length)
	if _, err := c.file.ReadAt(line, start); err != nil && err != io.EOF {
		return err
	}
	if entry, ok := parseTranscriptLine(line); ok {
		entry.Offset = start
		c.entries = append(c.entries, entry)
		c.parsed += length
	}
	return nil
}

// parseTranscriptLine drops unreadable lines, sidechain and meta turns, records that are
// not messages, and messages with no text or tool block.
func parseTranscriptLine(line []byte) (TranscriptEntry, bool) {
	var raw struct {
		rawClaudeTurn
		IsMeta bool `json:"isMeta"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &raw) != nil || raw.Message == nil || raw.IsSidechain || raw.IsMeta {
		return TranscriptEntry{}, false
	}
	blocks := slices.DeleteFunc(parseClaudeMessageContent(raw.Message.Content), func(b canonical.CanonicalBlock) bool {
		switch b.Kind {
		case canonical.BlockKindText:
			return b.Text == ""
		case canonical.BlockKindToolUse, canonical.BlockKindToolResult:
			return false
		default:
			return true
		}
	})
	if len(blocks) == 0 {
		return TranscriptEntry{}, false
	}
	role := canonical.RoleUser
	if raw.Message.Role == "assistant" {
		role = canonical.RoleAssistant
	}
	at, err := time.Parse(time.RFC3339Nano, raw.Timestamp)
	if err != nil {
		at = time.Time{}
	}
	return TranscriptEntry{UUID: raw.UUID, Role: role, Timestamp: at, Blocks: blocks}, true
}

// load fills the chunk cache with the bytes at [at, at+transcriptChunk).
func (c *pageReader) load(at int64) error {
	n := min(int64(transcriptChunk), c.size-at)
	if cap(c.chunk) < transcriptChunk {
		c.chunk = make([]byte, transcriptChunk)
	}
	c.chunk, c.chunkAt = c.chunk[:n], at
	if _, err := c.file.ReadAt(c.chunk, at); err != nil && err != io.EOF {
		return err
	}
	return nil
}

// lastNewline returns the offset of the last newline before pos, or -1.
func (c *pageReader) lastNewline(pos int64) (int64, error) {
	for pos > 0 {
		if pos <= c.chunkAt || pos > c.chunkAt+int64(len(c.chunk)) {
			if err := c.load(max(0, pos-transcriptChunk)); err != nil {
				return 0, err
			}
		}
		if i := bytes.LastIndexByte(c.chunk[:pos-c.chunkAt], '\n'); i >= 0 {
			return c.chunkAt + int64(i), nil
		}
		pos = c.chunkAt
	}
	return -1, nil
}

// nextNewline returns the offset of the first newline at or after pos, or -1.
func (c *pageReader) nextNewline(pos int64) (int64, error) {
	for pos < c.size {
		if pos < c.chunkAt || pos >= c.chunkAt+int64(len(c.chunk)) {
			if err := c.load(pos); err != nil {
				return 0, err
			}
		}
		if i := bytes.IndexByte(c.chunk[pos-c.chunkAt:], '\n'); i >= 0 {
			return pos + int64(i), nil
		}
		pos = c.chunkAt + int64(len(c.chunk))
	}
	return -1, nil
}

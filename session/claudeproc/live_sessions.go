package claudeproc

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tstapler/stapler-squad/session/domain"
)

const (
	// liveStartSkewMs tolerates clock steps between process creation and the record's startedAt.
	liveStartSkewMs = 2000
	// liveMaxRecordBytes caps one record; real ones are about 1 KiB.
	liveMaxRecordBytes = 64 << 10
	// liveMaxAncestors bounds the walk from a Claude process up to its pane process.
	liveMaxAncestors = 16
)

// LiveSession is Claude Code's own record of one running process
// (~/.claude/sessions/<pid>.json). SessionID follows /clear and /resume. The
// format is undocumented, so every field is checked before use.
type LiveSession struct {
	PID       int32  `json:"pid"`
	ProcStart string `json:"procStart"`
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd"`
	Tmux      string `json:"tmux"` // "<tmux session>:@<window>.%<pane>", empty outside tmux
	StartedAt int64  `json:"startedAt"`
	// Entrypoint is "sdk-*" for headless runs such as `claude -p`.
	Entrypoint string `json:"entrypoint"`

	ancestors []int32 // PID and its parents, filled by the first MatchPane that needs them
}

// sessionEnvKey is set on every process of a session by launch.ExtraEnv.
const sessionEnvKey = "STAPLER_SESSION_UUID"

// processEnv is what MatchSession additionally needs; without it nothing matches.
type processEnv interface {
	Environ(pid int32) ([]string, error)
}

// processTree is what matching a record to a pane needs from the process inspector.
type processTree interface {
	ParentPID(pid int32) (int32, error)
	CreateTime(pid int32) (int64, error)
	StartToken(pid int32) (string, bool)
}

// LiveSessions reads every usable record. A missing directory or an unreadable or
// unrecognised file is skipped: callers then fall back to their other sources.
func (d *HistoryFileDetector) LiveSessions() []LiveSession {
	home, err := d.resolveHomeDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(home, ".claude", "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var records []LiveSession
	for _, entry := range entries {
		// Regular files only: opening a FIFO would block the linker for good.
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := readCapped(filepath.Join(dir, entry.Name()), liveMaxRecordBytes)
		if err != nil {
			continue
		}
		var rec LiveSession
		if json.Unmarshal(data, &rec) != nil || rec.PID <= 0 || !domain.IsValidUUID(rec.SessionID) {
			continue
		}
		records = append(records, rec)
	}
	return records
}

// readCapped reads at most limit bytes; a longer record fails to parse.
func readCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- entry of a fixed directory
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	return io.ReadAll(io.LimitReader(f, limit))
}

// MatchPane returns the record of the Claude process running in the pane: the
// verified one closest to panePID in the process tree (deeper ones are Claude
// processes that Claude itself started). A headless run counts only as the pane
// process itself, so one Claude started cannot stand in for a parent whose record
// is missing. tmuxName, when both sides have one, must
// agree. ok is false when nothing matches or two records are equally close. It
// remembers each process's ancestry in records, so one slice serves one scan on
// one goroutine.
func (d *HistoryFileDetector) MatchPane(records []LiveSession, panePID int32, tmuxName string) (match LiveSession, ok bool) {
	tree, isTree := d.inspector.(processTree)
	if !isTree || panePID <= 0 {
		return LiveSession{}, false
	}
	best, tied := liveMaxAncestors+1, false
	for i := range records {
		rec := &records[i]
		if session, _, found := strings.Cut(rec.Tmux, ":"); found && tmuxName != "" && session != tmuxName {
			continue
		}
		if rec.ancestors == nil {
			rec.ancestors = ancestry(tree, rec.PID)
		}
		depth := slices.Index(rec.ancestors, panePID)
		if depth < 0 || depth > best || (depth > 0 && strings.HasPrefix(rec.Entrypoint, "sdk")) || !sameProcess(tree, *rec) {
			continue
		}
		tied = depth == best
		best, match = depth, *rec
	}
	if best > liveMaxAncestors || tied {
		return LiveSession{}, false
	}
	return match, true
}

// MatchSession returns the record of the Claude process carrying sessionUUID in its
// environment, for backends with no pane PID. Claude processes that Claude started
// inherit it, so only one with no such ancestor counts, and never a headless one.
// ok is false when none or several qualify.
func (d *HistoryFileDetector) MatchSession(records []LiveSession, sessionUUID string) (match LiveSession, ok bool) {
	tree, isTree := d.inspector.(processTree)
	env, hasEnv := d.inspector.(processEnv)
	if !isTree || !hasEnv || sessionUUID == "" {
		return LiveSession{}, false
	}
	owned := make(map[int32]*LiveSession)
	for i := range records {
		rec := &records[i]
		if !sameProcess(tree, *rec) {
			continue
		}
		vars, err := env.Environ(rec.PID)
		if err == nil && slices.Contains(vars, sessionEnvKey+"="+sessionUUID) {
			owned[rec.PID] = rec
		}
	}
	found := 0
	for pid, rec := range owned {
		if rec.ancestors == nil {
			rec.ancestors = ancestry(tree, pid)
		}
		nested := slices.ContainsFunc(rec.ancestors[1:], func(parent int32) bool { return owned[parent] != nil })
		if !nested && !strings.HasPrefix(rec.Entrypoint, "sdk") {
			match, found = *rec, found+1
		}
	}
	if found != 1 {
		return LiveSession{}, false
	}
	return match, true
}

// IsRunning reports whether a live Claude process says it is in the conversation.
func (d *HistoryFileDetector) IsRunning(conversationUUID string) bool {
	tree, ok := d.inspector.(processTree)
	if !ok {
		return false
	}
	return slices.ContainsFunc(d.LiveSessions(), func(rec LiveSession) bool {
		return rec.SessionID == conversationUUID && sameProcess(tree, rec)
	})
}

// ancestry lists pid and then each of its parents.
func ancestry(tree processTree, pid int32) []int32 {
	chain := []int32{pid}
	for len(chain) <= liveMaxAncestors {
		parent, err := tree.ParentPID(pid)
		if err != nil || parent <= 1 {
			break
		}
		pid = parent
		chain = append(chain, pid)
	}
	return chain
}

// sameProcess reports whether the process now holding rec.PID is the one that
// wrote rec, so a leftover file cannot speak for a reused PID.
func sameProcess(tree processTree, rec LiveSession) bool {
	if token, ok := tree.StartToken(rec.PID); ok {
		if _, err := strconv.ParseUint(rec.ProcStart, 10, 64); err == nil {
			return rec.ProcStart == token
		}
	}
	// No comparable start token (macOS): a process that reused the PID was
	// created after the stale record's process had started.
	created, err := tree.CreateTime(rec.PID)
	return err == nil && rec.StartedAt > 0 && created <= rec.StartedAt+liveStartSkewMs
}

// Transcript returns the history file of the record's conversation, looking first
// under its working directory and then in every project (a resumed conversation
// can live elsewhere). ok is false until Claude has written the file.
func (d *HistoryFileDetector) Transcript(rec LiveSession) (*HistoryFileInfo, bool) {
	home, err := d.resolveHomeDir()
	if err != nil || !domain.IsValidUUID(rec.SessionID) {
		return nil, false
	}
	projects := filepath.Join(home, ".claude", "projects")
	dirs := []string{ClaudeProjectDirName(rec.CWD)}
	if _, err := os.Stat(filepath.Join(projects, dirs[0], rec.SessionID+".jsonl")); err != nil {
		entries, _ := os.ReadDir(projects)
		dirs = dirs[:0]
		for _, entry := range entries {
			dirs = append(dirs, entry.Name())
		}
	}
	for _, dir := range dirs {
		path := filepath.Join(projects, dir, rec.SessionID+".jsonl")
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return &HistoryFileInfo{
				ConversationUUID: rec.SessionID,
				HistoryFilePath:  path,
				ProjectDir:       dir,
				ModTime:          st.ModTime(),
			}, true
		}
	}
	return nil, false
}

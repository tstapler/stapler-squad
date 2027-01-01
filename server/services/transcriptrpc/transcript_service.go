// Package transcriptrpc serves TranscriptService: pages of a live Claude session's
// conversation, read from the transcript file the session is linked to.
package transcriptrpc

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/canonical"
	"github.com/tstapler/stapler-squad/session/historyadapters"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/programkind"
)

// Caps per block; a cut block is marked truncated and reports its original size.
const (
	maxTextBytes       = 64 << 10
	maxToolResultBytes = 8 << 10
	maxToolInputBytes  = 8 << 10
)

// LiveSessions finds a running or tracked session by id.
type LiveSessions interface {
	FindLiveInstance(sessionID string) *instance.Instance
}

// TranscriptService implements the TranscriptService ConnectRPC handler.
type TranscriptService struct {
	sessions LiveSessions
}

// NewTranscriptService reads sessions from sessions and obeys the session_chat flag.
func NewTranscriptService(sessions LiveSessions) *TranscriptService {
	return &TranscriptService{sessions: sessions}
}

// GetTranscript returns one page of the conversation linked to the session now, so a
// cleared or replaced conversation is picked up by the next call.
// +api: transcript:get
func (s *TranscriptService) GetTranscript(
	_ context.Context,
	req *connect.Request[sessionv1.GetTranscriptRequest],
) (*connect.Response[sessionv1.GetTranscriptResponse], error) {
	msg := req.Msg
	if !config.LoadConfig().GetFeatureFlag(config.SessionChatFlag) {
		return unavailable(sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_FLAG_OFF), nil
	}
	if msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session_id is required"))
	}
	inst := s.sessions.FindLiveInstance(msg.SessionId)
	if inst == nil {
		return unavailable(sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_SESSION_NOT_FOUND), nil
	}
	snap := inst.Snapshot()
	if !programkind.IsClaude(snap.Program) {
		return unavailable(sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_UNSUPPORTED_PROGRAM), nil
	}
	if snap.HistoryFilePath == "" {
		return unavailable(sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_NO_CONVERSATION), nil
	}

	conversation := strings.TrimSuffix(filepath.Base(snap.HistoryFilePath), ".jsonl")
	direction, replaced := direction(msg.Direction), msg.ConversationId != "" && msg.ConversationId != conversation
	if replaced {
		direction = historyadapters.TranscriptNewest
	}
	page, err := historyadapters.ReadTranscriptPage(snap.HistoryFilePath, direction, msg.Cursor, int(msg.Limit))
	if errors.Is(err, fs.ErrNotExist) {
		return unavailable(sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_NO_CONVERSATION), nil
	}
	if err != nil {
		log.Warn("transcript read failed", "session", msg.SessionId, "error", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not read the conversation"))
	}
	resp := &sessionv1.GetTranscriptResponse{
		Availability:   sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_OK,
		OlderCursor:    page.OlderCursor,
		NewerCursor:    page.NewerCursor,
		HasOlder:       page.HasOlder,
		ConversationId: conversation,
		HasNewer:       page.HasNewer,
		Reset_:         replaced || page.Reset,
	}
	redactor := historyadapters.NewInhibitionEngine()
	for _, entry := range page.Entries {
		// Redact before capping, so a cut cannot split a credential past recognition.
		turn := redactor.SanitizeTurn(canonical.CanonicalTurn{Blocks: entry.Blocks})
		entry.Blocks = turn.Blocks
		resp.Entries = append(resp.Entries, entryToProto(entry))
	}
	return connect.NewResponse(resp), nil
}

func unavailable(why sessionv1.TranscriptAvailability) *connect.Response[sessionv1.GetTranscriptResponse] {
	return connect.NewResponse(&sessionv1.GetTranscriptResponse{Availability: why})
}

func direction(d sessionv1.TranscriptDirection) historyadapters.TranscriptDirection {
	switch d {
	case sessionv1.TranscriptDirection_TRANSCRIPT_DIRECTION_OLDER:
		return historyadapters.TranscriptOlder
	case sessionv1.TranscriptDirection_TRANSCRIPT_DIRECTION_NEWER:
		return historyadapters.TranscriptNewer
	default:
		return historyadapters.TranscriptNewest
	}
}

func entryToProto(entry historyadapters.TranscriptEntry) *sessionv1.TranscriptEntry {
	out := &sessionv1.TranscriptEntry{
		Offset:       entry.Offset,
		Id:           entry.UUID,
		Role:         role(entry.Role),
		Omitted:      entry.Omitted,
		OmittedBytes: entry.OmittedBytes,
	}
	if !entry.Timestamp.IsZero() {
		out.Timestamp = timestamppb.New(entry.Timestamp)
	}
	for _, block := range entry.Blocks {
		out.Blocks = append(out.Blocks, blockToProto(block))
	}
	return out
}

func role(r canonical.CanonicalRole) sessionv1.TranscriptRole {
	if r == canonical.RoleAssistant {
		return sessionv1.TranscriptRole_TRANSCRIPT_ROLE_ASSISTANT
	}
	return sessionv1.TranscriptRole_TRANSCRIPT_ROLE_USER
}

func blockToProto(b canonical.CanonicalBlock) *sessionv1.TranscriptBlock {
	out := &sessionv1.TranscriptBlock{ToolName: b.ToolName, IsError: b.ToolResultIsError}
	switch b.Kind {
	case canonical.BlockKindToolUse:
		out.Kind, out.ToolUseId = sessionv1.TranscriptBlockKind_TRANSCRIPT_BLOCK_KIND_TOOL_USE, b.ToolID
		out.ToolInputJson = capped(out, string(b.ToolArgs), maxToolInputBytes)
	case canonical.BlockKindToolResult:
		out.Kind, out.ToolUseId = sessionv1.TranscriptBlockKind_TRANSCRIPT_BLOCK_KIND_TOOL_RESULT, b.ToolResultID
		out.Text = capped(out, b.ToolResultContent, maxToolResultBytes)
	default:
		out.Kind = sessionv1.TranscriptBlockKind_TRANSCRIPT_BLOCK_KIND_TEXT
		out.Text = capped(out, b.Text, maxTextBytes)
	}
	return out
}

// capped records the original size on out and cuts s to limit bytes on a rune boundary.
// A proto string must be valid UTF-8, which raw tool input need not be.
func capped(out *sessionv1.TranscriptBlock, s string, limit int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	out.OriginalBytes = int64(len(s))
	if s != "" {
		out.OriginalLines = int32(strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1) // #nosec G115 -- bounded by the line cap of the reader
	}
	if len(s) <= limit {
		return s
	}
	out.Truncated = true
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

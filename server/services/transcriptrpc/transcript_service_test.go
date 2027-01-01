package transcriptrpc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

type sessions map[string]*instance.Instance

func (s sessions) FindLiveInstance(id string) *instance.Instance { return s[id] }

// setChat writes session_chat into a config dir private to this test.
func setChat(t *testing.T, on bool) {
	t.Helper()
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.SessionChatFlag, on))
}

func session(program string) *instance.Instance {
	return instance.NewWithData(fields.Data{Title: "t", Program: program})
}

func transcript(t *testing.T, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return path
}

func said(text string) string {
	return fmt.Sprintf(`{"uuid":%q,"timestamp":"2026-12-01T09:00:00Z","message":{"role":"user","content":%q}}`, text, text)
}

func get(t *testing.T, s *TranscriptService, req *sessionv1.GetTranscriptRequest) *sessionv1.GetTranscriptResponse {
	t.Helper()
	resp, err := s.GetTranscript(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	return resp.Msg
}

func TestTranscriptService_should_FollowLinkedFile_When_ConversationCleared(t *testing.T) {
	setChat(t, true)
	inst := session("claude")
	inst.SetHistoryInfo("one", transcript(t, "one", said("first")))
	svc := NewTranscriptService(sessions{"s": inst})

	before := get(t, svc, &sessionv1.GetTranscriptRequest{SessionId: "s"})
	require.Equal(t, sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_OK, before.Availability)
	assert.Equal(t, "one", before.ConversationId)
	assert.False(t, before.Reset_)
	require.Len(t, before.Entries, 1)
	assert.Equal(t, sessionv1.TranscriptRole_TRANSCRIPT_ROLE_USER, before.Entries[0].Role)
	assert.False(t, before.HasNewer)
	assert.NotNil(t, before.Entries[0].Timestamp)

	inst.SetHistoryInfo("two", transcript(t, "two", said("second")))
	after := get(t, svc, &sessionv1.GetTranscriptRequest{
		SessionId: "s", ConversationId: before.ConversationId,
		Direction: sessionv1.TranscriptDirection_TRANSCRIPT_DIRECTION_NEWER, Cursor: before.NewerCursor,
	})
	assert.True(t, after.Reset_)
	assert.Equal(t, "two", after.ConversationId)
	require.Len(t, after.Entries, 1)
	assert.Equal(t, "second", after.Entries[0].Blocks[0].Text)
}

func TestTranscriptService_should_CapBlocks_When_ToolOutputIsLarge(t *testing.T) {
	setChat(t, true)
	inst := session("claude")
	output := strings.Repeat("é\n", maxToolResultBytes)
	inst.SetHistoryInfo("c", transcript(t, "c",
		fmt.Sprintf(`{"message":{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"Bash","input":{"command":%q}}]}}`, strings.Repeat("x", maxToolInputBytes)),
		fmt.Sprintf(`{"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","is_error":true,"content":%q}]}}`, output),
	))

	resp := get(t, NewTranscriptService(sessions{"s": inst}), &sessionv1.GetTranscriptRequest{SessionId: "s"})

	require.Len(t, resp.Entries, 2)
	use, result := resp.Entries[0].Blocks[0], resp.Entries[1].Blocks[0]
	assert.Equal(t, sessionv1.TranscriptBlockKind_TRANSCRIPT_BLOCK_KIND_TOOL_USE, use.Kind)
	assert.True(t, use.Truncated)
	assert.Len(t, use.ToolInputJson, maxToolInputBytes)
	assert.Equal(t, sessionv1.TranscriptBlockKind_TRANSCRIPT_BLOCK_KIND_TOOL_RESULT, result.Kind)
	assert.Equal(t, "t", result.ToolUseId)
	assert.True(t, result.IsError)
	assert.True(t, result.Truncated)
	assert.LessOrEqual(t, len(result.Text), maxToolResultBytes)
	assert.True(t, utf8.ValidString(result.Text))
	assert.Equal(t, int64(len(output)), result.OriginalBytes)
	assert.Equal(t, int32(maxToolResultBytes), result.OriginalLines)
}

func TestTranscriptService_should_RedactCredentials_When_BlocksCarryThem(t *testing.T) {
	setChat(t, true)
	inst := session("claude")
	key := "AKIA" + strings.Repeat("Q", 16)
	inst.SetHistoryInfo("c", transcript(t, "c",
		fmt.Sprintf(`{"message":{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"Bash","input":{"env":["KEY=%s"]}}]}}`, key),
		fmt.Sprintf(`{"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"%s%s"}]}]}}`,
			strings.Repeat("a", maxToolResultBytes-10), " "+key),
		said("my key is "+key),
	))

	resp := get(t, NewTranscriptService(sessions{"s": inst}), &sessionv1.GetTranscriptRequest{SessionId: "s"})

	require.Len(t, resp.Entries, 3)
	assert.Equal(t, sessionv1.TranscriptRole_TRANSCRIPT_ROLE_ASSISTANT, resp.Entries[0].Role)
	for _, e := range resp.Entries {
		shown := e.Blocks[0].Text + e.Blocks[0].ToolInputJson
		assert.NotContains(t, shown, "AKIA")
	}
	assert.Contains(t, resp.Entries[0].Blocks[0].ToolInputJson, "[REDACTED_CREDENTIAL]")
}

func TestTranscriptService_should_SayWhy_When_ThereIsNoTranscriptToShow(t *testing.T) {
	setChat(t, true)
	gone := session("claude")
	gone.SetHistoryInfo("c", filepath.Join(t.TempDir(), "missing.jsonl"))
	svc := NewTranscriptService(sessions{"unlinked": session("claude"), "shell": session("bash"), "gone": gone})
	for id, want := range map[string]sessionv1.TranscriptAvailability{
		"unlinked": sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_NO_CONVERSATION,
		"gone":     sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_NO_CONVERSATION,
		"shell":    sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_UNSUPPORTED_PROGRAM,
		"nobody":   sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_SESSION_NOT_FOUND,
	} {
		assert.Equal(t, want, get(t, svc, &sessionv1.GetTranscriptRequest{SessionId: id}).Availability, id)
	}
	_, err := svc.GetTranscript(t.Context(), connect.NewRequest(&sessionv1.GetTranscriptRequest{}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	setChat(t, false)
	assert.Equal(t, sessionv1.TranscriptAvailability_TRANSCRIPT_AVAILABILITY_FLAG_OFF,
		get(t, svc, &sessionv1.GetTranscriptRequest{SessionId: "unlinked"}).Availability)
}

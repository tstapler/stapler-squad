package qareply

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

const skipUntilS1Reviewed = "blocked on S1 owner review: research/spike-S1.md"

// askToolInput is the real AskUserQuestion tool_input shape (spike S1, 2.1.303).
func askToolInput(question string, labels ...string) map[string]interface{} {
	opts := make([]interface{}, len(labels))
	for i, l := range labels {
		opts[i] = map[string]interface{}{"label": l, "description": "d"}
	}
	return map[string]interface{}{"questions": []interface{}{map[string]interface{}{
		"question": question, "header": "Cache", "multiSelect": false, "options": opts,
	}}}
}

type hookReplyEnv struct {
	storage  *session.Storage
	acks     *recordingAcks
	resolver *HookReplyResolver
	flags    *fakeActionFlags
}

func newHookReplyEnv(t *testing.T) *hookReplyEnv {
	t.Helper()
	e := &hookReplyEnv{storage: svctest.CreateTestStorage(t), acks: &recordingAcks{}, flags: &fakeActionFlags{off: map[string]bool{}}}
	e.resolver = &HookReplyResolver{rows: e.storage, flags: e.flags, acks: e.acks}
	return e
}

// openRow stores an unanswered single-question hook row for sessionUUID.
func (e *hookReplyEnv) openRow(t *testing.T, sessionUUID, question string, multi bool, labels ...string) string {
	t.Helper()
	opts := make([]domain.Option, len(labels))
	for i, l := range labels {
		opts[i] = domain.Option{Label: l}
	}
	payload, err := domain.NewQuestionPayload([]domain.Question{{Text: question, Header: "Cache", Options: opts, MultiSelect: multi}})
	require.NoError(t, err)
	gr, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: sessionUUID, Source: domain.QuestionSourceHook,
		AskerSessionUUID: sessionUUID, Payload: payload, HookCallID: domain.HookCallID("toolu_" + uuid.NewString()),
	})
	require.NoError(t, err)
	row, err := e.storage.CreateMirroredGuidanceRequest(context.Background(), gr, 0)
	require.NoError(t, err)
	return row.ID
}

func (e *hookReplyEnv) row(t *testing.T, id string) *domain.GuidanceRequestData {
	t.Helper()
	row, err := e.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
	require.NoError(t, err)
	return row
}

// A stored answer is redacted, so it must still find the raw label the dialog shows,
// and the hook must answer with that raw label.
func TestHookReply_ShouldServeAnOptionWhoseLabelWasRedacted(t *testing.T) {
	e := newHookReplyEnv(t)
	raw := "use ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	redacted := questionkit.RedactAnswer(raw)
	require.NotEqual(t, raw, redacted)
	id := e.openRow(t, "s1", "Which token?", false, redacted, "Other")
	pre, err := e.resolver.PreAnswer(context.Background(), id, redacted)
	require.NoError(t, err)
	require.True(t, pre)

	out := e.resolver.Reply(context.Background(), "s1", askToolInput("Which token?", raw, "Other"))

	require.NotNil(t, out)
	body, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(body), raw)
}

// Two options that redact to the same text cannot be told apart from the stored
// answer, so the hook must leave the dialog to the operator.
func TestHookReply_ShouldNotGuess_WhenTwoLabelsRedactAlike(t *testing.T) {
	e := newHookReplyEnv(t)
	first := "use ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	second := "use ghp_ZYXWVUTSRQPONMLKJIHGFEDCBA9876543210"
	redacted := questionkit.RedactAnswer(first)
	require.Equal(t, redacted, questionkit.RedactAnswer(second))
	id := e.openRow(t, "s1", "Which token?", false, redacted, "Other")
	pre, err := e.resolver.PreAnswer(context.Background(), id, redacted)
	require.NoError(t, err)
	require.True(t, pre)

	out := e.resolver.Reply(context.Background(), "s1", askToolInput("Which token?", first, second, "Other"))

	assert.Nil(t, out)
}

// The dialog's labels are sanitised (control characters become spaces) before
// they are stored, so a stored answer must match a label that had them.
func TestHookReply_ShouldMatchALabelWithControlCharacters(t *testing.T) {
	e := newHookReplyEnv(t)
	raw := "Redis\tcluster"
	id := e.openRow(t, "s1", "Which cache?", false, questionkit.SanitizeNotificationText(raw), "Other")
	pre, err := e.resolver.PreAnswer(context.Background(), id, questionkit.SanitizeNotificationText(raw))
	require.NoError(t, err)
	require.True(t, pre)

	out := e.resolver.Reply(context.Background(), "s1", askToolInput("Which cache?", raw, "Other"))

	assert.NotNil(t, out)
}

func TestHookReply_ShouldReturnAllowWithAnswers_WhenARowWasPreAnswered(t *testing.T) {
	e := newHookReplyEnv(t)
	id := e.openRow(t, "s1", "Which cache?", false, "Redis", "Memcached")
	pre, err := e.resolver.PreAnswer(context.Background(), id, "Memcached")
	require.NoError(t, err)
	require.True(t, pre)
	input := askToolInput("Which cache?", "Redis", "Memcached")

	out := e.resolver.Reply(context.Background(), "s1", input)

	require.NotNil(t, out)
	body, err := json.Marshal(out)
	require.NoError(t, err)
	var got struct {
		HookSpecificOutput struct {
			HookEventName      string `json:"hookEventName"`
			PermissionDecision string `json:"permissionDecision"`
			UpdatedInput       struct {
				Questions []map[string]any  `json:"questions"`
				Answers   map[string]string `json:"answers"`
			} `json:"updatedInput"`
		} `json:"hookSpecificOutput"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	h := got.HookSpecificOutput
	assert.Equal(t, "PreToolUse", h.HookEventName)
	assert.Equal(t, "allow", h.PermissionDecision)
	assert.Equal(t, map[string]string{"Which cache?": "Memcached"}, h.UpdatedInput.Answers, "keyed by the full question text")
	assert.Len(t, h.UpdatedInput.Questions, 1, "the questions are echoed back")
	assert.Equal(t, "Which cache?", h.UpdatedInput.Questions[0]["question"])

	row := e.row(t, id)
	assert.Equal(t, domain.DeliveryStateSent, row.DeliveryState)
	assert.Equal(t, domain.DeliveryRouteHookReply, row.DeliveryRoute)
	sent := e.acks.all()
	require.Len(t, sent, 1)
	assert.Equal(t, domain.DeliveryRouteHookReply, sent[0].Route)
	assert.Nil(t, e.resolver.Reply(context.Background(), "s1", input), "an answer is served once")
}

func TestHookReply_ShouldReturnNothing_WhenNoRowMatchesTheQuestionSessionOrLabel(t *testing.T) {
	e := newHookReplyEnv(t)
	id := e.openRow(t, "s1", "Which cache?", false, "Redis", "Memcached")
	_, err := e.resolver.PreAnswer(context.Background(), id, "Redis")
	require.NoError(t, err)

	tests := []struct {
		name    string
		session string
		input   map[string]interface{}
	}{
		{"another session", "s2", askToolInput("Which cache?", "Redis", "Memcached")},
		{"another question", "s1", askToolInput("Which region?", "Redis", "Memcached")},
		{"the answer is not an option now", "s1", askToolInput("Which cache?", "Memcached", "None")},
		{"not a replyable shape", "s1", map[string]interface{}{"prompt": "?"}},
		{"no session", "", askToolInput("Which cache?", "Redis", "Memcached")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Nil(t, e.resolver.Reply(context.Background(), tt.session, tt.input))
			assert.Equal(t, domain.DeliveryStatePending, e.row(t, id).DeliveryState, "the row is untouched")
		})
	}
}

func TestHookReply_ShouldLeaveAnUnansweredRowToTheDialog(t *testing.T) {
	e := newHookReplyEnv(t)
	id := e.openRow(t, "s1", "Which cache?", false, "Redis", "Memcached")

	assert.Nil(t, e.resolver.Reply(context.Background(), "s1", askToolInput("Which cache?", "Redis", "Memcached")))
	assert.Empty(t, e.row(t, id).DeliveryState)
}

func TestHookReply_ShouldStayClosed_WhenTheAnswerFlagIsOff(t *testing.T) {
	e := newHookReplyEnv(t)
	id := e.openRow(t, "s1", "Which cache?", false, "Redis", "Memcached")
	_, err := e.resolver.PreAnswer(context.Background(), id, "Redis")
	require.NoError(t, err)
	e.flags.answerOff = true

	assert.Nil(t, e.resolver.Reply(context.Background(), "s1", askToolInput("Which cache?", "Redis", "Memcached")))
	assert.Equal(t, domain.DeliveryStatePending, e.row(t, id).DeliveryState)
}

func TestHookReply_PreAnswer_ShouldRefuseASecondAnswer(t *testing.T) {
	e := newHookReplyEnv(t)
	id := e.openRow(t, "s1", "Which cache?", false, "Redis", "Memcached")

	first, err := e.resolver.PreAnswer(context.Background(), id, "Redis")
	require.NoError(t, err)
	second, err := e.resolver.PreAnswer(context.Background(), id, "Memcached")
	require.NoError(t, err)

	assert.True(t, first)
	assert.False(t, second)
	assert.Equal(t, "Redis", e.row(t, id).Answer)
}

// All stages are configured open, but the compiled S1 evidence is false, so the
// production flag composition keeps the rung closed.
func TestHookReply_ShouldStayClosedUnderProductionFlags_WhileS1IsNotRecorded(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	cfg := config.LoadConfig()
	for _, sc := range []string{flagsvc.ScopeStageRender, flagsvc.ScopeStageAnswer, flagsvc.ScopeStageHookReply} {
		require.NoError(t, cfg.SetFeatureFlagScope(flagsvc.AskUserQuestionStructuredFlagName, sc, true))
	}
	require.NoError(t, cfg.SetFeatureFlagScope(flagsvc.NotificationInlineActionsFlagName, flagsvc.ScopePrefixAction+flagsvc.ActionKindAnswerQuestion, true))
	e := newHookReplyEnv(t)
	e.resolver.flags = notifyactions.NewConfigFlags(flagsvc.CompiledFlagEvidence, flagsvc.FlagReader{Reg: testFlagRegistry()})
	id := e.openRow(t, "s1", "Which cache?", false, "Redis")
	_, err := e.resolver.PreAnswer(context.Background(), id, "Redis")
	require.NoError(t, err)

	out := e.resolver.Reply(context.Background(), "s1", askToolInput("Which cache?", "Redis"))

	if flagsvc.SpikeS1HookReplyPassed {
		require.NotNil(t, out, "S1 is recorded and every stage is open")
		return
	}
	assert.Nil(t, out)
}

// HookReply_* from the plan: the end-to-end rung through the real flag chain.
func TestHookReply_ShouldServeThroughTheRealFlagChain_WhenS1IsRecorded(t *testing.T) {
	if !flagsvc.SpikeS1HookReplyPassed {
		t.Skip(skipUntilS1Reviewed)
	}
	svctest.WithIsolatedStateDir(t)
	cfg := config.LoadConfig()
	for _, sc := range []string{flagsvc.ScopeStageRender, flagsvc.ScopeStageAnswer, flagsvc.ScopeStageHookReply} {
		require.NoError(t, cfg.SetFeatureFlagScope(flagsvc.AskUserQuestionStructuredFlagName, sc, true))
	}
	require.NoError(t, cfg.SetFeatureFlagScope(flagsvc.NotificationInlineActionsFlagName, flagsvc.ScopePrefixAction+flagsvc.ActionKindAnswerQuestion, true))
	e := newHookReplyEnv(t)
	e.resolver.flags = notifyactions.NewConfigFlags(flagsvc.CompiledFlagEvidence, flagsvc.FlagReader{Reg: testFlagRegistry()})
	id := e.openRow(t, "s1", "Which cache?", false, "Redis")
	_, err := e.resolver.PreAnswer(context.Background(), id, "Redis")
	require.NoError(t, err)

	assert.NotNil(t, e.resolver.Reply(context.Background(), "s1", askToolInput("Which cache?", "Redis")))
}

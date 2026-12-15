package sessionmove

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

func TestDryRun_should_WarnTranscriptNotLinked_When_ClaudeSessionHasNoConversationID(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Projection.ClaudeConversationID = ""

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

	require.NoError(t, err)
	assert.False(t, resp.Blocking(), "the move still works, from the handoff summary")
	status, ok := checkStatus(resp.Checks, CheckTranscriptLinked)
	require.True(t, ok)
	assert.Equal(t, CheckWarn, status)
	assert.Equal(t, string(movespec.FallbackTranscriptNotLinked), CheckTranscriptLinked)
}

func TestDryRun_should_PassTranscriptLinked_When_ConversationIDIsKnown(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Projection.ClaudeConversationID = "conv-1"

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

	require.NoError(t, err)
	status, ok := checkStatus(resp.Checks, CheckTranscriptLinked)
	require.True(t, ok)
	assert.Equal(t, CheckPass, status)
}

func TestDryRun_should_OmitTranscriptCheck_When_ProgramCarriesNoTranscript(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.info.Projection.ProgramKind = movespec.ProgramPi

	resp, err := a.svc.DryRun(context.Background(), testUUID, b.id)

	require.NoError(t, err)
	_, ok := checkStatus(resp.Checks, CheckTranscriptLinked)
	assert.False(t, ok)
}

func TestStartMove_should_RecordAndWarnFallbackReason_When_QuiesceFoundNoTranscriptLinked(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, nil)
	a.session.quiesce.TranscriptNotLinked = true
	var warnings []MoveWarning
	a.svc.OnWarning = func(w MoveWarning) { warnings = append(warnings, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err, "an unlinked transcript never blocks the move")
	assert.Equal(t, movespec.FallbackTranscriptNotLinked, mustMove(t, a, id).FallbackReason)
	require.Len(t, warnings, 1)
	assert.Equal(t, id, warnings[0].MoveID)
	assert.Equal(t, string(movespec.FallbackTranscriptNotLinked), warnings[0].Code)
}

func TestStartMove_should_RecordNoFallback_When_TranscriptCarried(t *testing.T) {
	t.Parallel()
	a, b := movePair(t, []byte("conversation"))
	var warnings []MoveWarning
	a.svc.OnWarning = func(w MoveWarning) { warnings = append(warnings, w) }

	id, err := a.svc.StartMove(context.Background(), testUUID, b.id, StartOptions{})

	require.NoError(t, err)
	assert.Empty(t, mustMove(t, a, id).FallbackReason)
	assert.Empty(t, warnings)
}

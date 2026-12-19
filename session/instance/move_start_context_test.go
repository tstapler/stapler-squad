package instance_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/procbackend"
)

func movedInstance(t *testing.T, title string, archivedAt *time.Time) (*instance.Instance, *procbackendtest.MockTmuxManager) {
	t.Helper()
	mock := &procbackendtest.MockTmuxManager{}
	inst := instance.NewWithData(fields.Data{Title: title, Status: domain.Stopped, ArchivedAt: archivedAt})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mock))
	return inst, mock
}

func TestRecoverFromStaleResume_should_FallBackToSummaryVisibly_When_MovedSessionResumeIsStale(t *testing.T) {
	t.Parallel()
	inst, mock := movedInstance(t, "moved-stale-resume", nil)
	var reasons []movespec.FallbackReason
	inst.SetMoveStartContext(&instance.MoveStartContext{
		MoveID:         "move_01",
		HandoffSummary: "We were migrating the parser; tests in parser_test.go still fail.",
		OnFallback:     func(r movespec.FallbackReason) { reasons = append(reasons, r) },
	})

	inst.RecoverFromStaleResumeForTest()
	inst.RecoverFromStaleResumeForTest() // a second stale exit must not double count

	assert.Equal(t, []movespec.FallbackReason{movespec.FallbackResumeNotFound}, reasons, "one explicit fallback, counted once")
	assert.Contains(t, inst.Snapshot().InitialPrompt, "migrating the parser", "the session restarts from the handoff summary")
	assert.Positive(t, mock.StartCalls)
}

func TestRecoverFromStaleResume_should_NotFallBack_When_MovedSessionIsArchived(t *testing.T) {
	t.Parallel()
	archivedAt := time.Now()
	inst, mock := movedInstance(t, "moved-archived", &archivedAt)
	fired := 0
	inst.SetMoveStartContext(&instance.MoveStartContext{HandoffSummary: "s", OnFallback: func(movespec.FallbackReason) { fired++ }})

	inst.RecoverFromStaleResumeForTest()

	assert.Zero(t, fired)
	assert.Zero(t, mock.StartCalls)
}

func TestRecoverFromStaleResume_should_KeepOrdinaryBehaviour_When_NoMoveContextSet(t *testing.T) {
	t.Parallel()
	inst, mock := movedInstance(t, "ordinary-stale-resume", nil)

	inst.RecoverFromStaleResumeForTest()

	assert.Positive(t, mock.StartCalls, "an ordinary session still clears the UUID and restarts fresh")
	assert.Empty(t, inst.Snapshot().InitialPrompt, "no summary seed for an ordinary session")
}

func TestRecoverFromStaleResume_should_RestartWithoutSeed_When_SummaryUnavailable(t *testing.T) {
	t.Parallel()
	inst, mock := movedInstance(t, "moved-no-summary", nil)
	var got movespec.FallbackReason
	inst.SetMoveStartContext(&instance.MoveStartContext{OnFallback: func(r movespec.FallbackReason) { got = r }})

	inst.RecoverFromStaleResumeForTest()

	require.Equal(t, movespec.FallbackResumeNotFound, got, "the fallback is explicit even with no summary")
	assert.Empty(t, inst.Snapshot().InitialPrompt)
	assert.Positive(t, mock.StartCalls)
}

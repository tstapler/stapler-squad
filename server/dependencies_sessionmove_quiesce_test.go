package server

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakePane struct {
	calls      []string
	alive      bool
	aliveFor   int // Alive reports true this many more times before reporting dead
	stopErr    error
	restartErr error
}

func (p *fakePane) Interrupt(context.Context, movespec.SessionUUID) error {
	p.calls = append(p.calls, "interrupt")
	return errors.New("ignored")
}
func (p *fakePane) Stop(context.Context, movespec.SessionUUID) error {
	p.calls = append(p.calls, "stop")
	return p.stopErr
}
func (p *fakePane) Restart(context.Context, movespec.SessionUUID) error {
	p.calls = append(p.calls, "restart")
	return p.restartErr
}
func (p *fakePane) Alive(context.Context, movespec.SessionUUID) (bool, error) {
	p.calls = append(p.calls, "alive")
	if p.aliveFor > 0 {
		p.aliveFor--
		return true, nil
	}
	return p.alive, nil
}
func (p *fakePane) Busy(movespec.SessionUUID) (bool, []string) { return true, []string{"a"} }

type fakeCommitter struct {
	called  *[]string
	in      movegit.CommitInput
	res     movegit.CommitResult
	err     error
	invoked bool
}

func (c *fakeCommitter) CommitDirty(_ context.Context, in movegit.CommitInput) (movegit.CommitResult, error) {
	c.invoked, c.in = true, in
	if c.called != nil {
		*c.called = append(*c.called, "commit")
	}
	return c.res, c.err
}

func newQuiescer(p *fakePane, c *fakeCommitter) liveMoveQuiescer {
	return liveMoveQuiescer{
		Pane: p, Committer: c,
		Dir:          func(movespec.SessionUUID) (string, bool) { return "/wt", true },
		Transcript:   func(movespec.SessionUUID) string { return "/t.jsonl" },
		AllowSecrets: func(movespec.SessionUUID) bool { return false },
	}
}

func TestLiveMoveQuiescer_should_StopVerifyThenCommit_When_Interrupting(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{}, &fakeCommitter{res: movegit.CommitResult{Tip: "tip1", Committed: true}}
	c.called = &p.calls
	res, err := newQuiescer(p, c).Quiesce(context.Background(), "u", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"interrupt", "stop", "alive", "commit"}, p.calls, "the commit must follow the dead-pane proof")
	assert.Equal(t, sessionmove.QuiesceResult{TipSHA: "tip1", TranscriptPath: "/t.jsonl", PaneDeadVerified: true}, res)
	assert.Equal(t, "/wt", c.in.Dir)
}

func TestLiveMoveQuiescer_should_SkipInterrupt_When_NotRequested(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{}, &fakeCommitter{}
	_, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
	require.NoError(t, err)
	assert.NotContains(t, p.calls, "interrupt")
}

func TestLiveMoveQuiescer_should_NotCommit_When_PaneStillAlive(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{alive: true}, &fakeCommitter{}
	_, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
	assert.ErrorIs(t, err, sessionmove.ErrPaneAlive)
	assert.False(t, c.invoked)
}

func TestLiveMoveQuiescer_should_NotCommit_When_StopFails(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{stopErr: errors.New("x")}, &fakeCommitter{}
	_, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
	assert.Error(t, err)
	assert.False(t, c.invoked)
}

func TestLiveMoveQuiescer_should_SurfaceSecretRefusal_When_CommitBlocked(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{}, &fakeCommitter{err: movegit.ErrSecretInCommitSet}
	_, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
	assert.ErrorIs(t, err, movegit.ErrSecretInCommitSet)
}

func TestLiveMoveQuiescer_should_PassSecretOverride_When_Allowed(t *testing.T) {
	t.Parallel()
	p, c := &fakePane{}, &fakeCommitter{}
	q := newQuiescer(p, c)
	q.AllowSecrets = func(movespec.SessionUUID) bool { return true }
	_, err := q.Quiesce(context.Background(), "u", false)
	require.NoError(t, err)
	assert.True(t, c.in.AllowSecrets)
}

func TestLiveMoveQuiescer_should_RestartPane_When_Resumed(t *testing.T) {
	t.Parallel()
	p := &fakePane{}
	require.NoError(t, newQuiescer(p, &fakeCommitter{}).Resume(context.Background(), "u"))
	assert.Equal(t, []string{"restart"}, p.calls)
}

func TestLiveMoveQuiescer_should_WaitForPaneExit_When_PaneDiesLate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{aliveFor: 3}, &fakeCommitter{res: movegit.CommitResult{Tip: "tip1"}}
		start := time.Now()
		res, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
		require.NoError(t, err)
		assert.True(t, res.PaneDeadVerified)
		assert.True(t, c.invoked)
		assert.Equal(t, 4, len(p.calls)-1, "three alive polls then one dead")
		assert.Less(t, time.Since(start), paneExitTimeout)
	})
}

func TestLiveMoveQuiescer_should_ReturnPaneAliveAfterTimeout_When_PaneNeverDies(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{alive: true}, &fakeCommitter{}
		start := time.Now()
		_, err := newQuiescer(p, c).Quiesce(context.Background(), "u", false)
		assert.ErrorIs(t, err, sessionmove.ErrPaneAlive)
		assert.False(t, c.invoked)
		assert.GreaterOrEqual(t, time.Since(start), paneExitTimeout)
	})
}

func TestLiveMoveQuiescer_should_StopPolling_When_ContextCancelled(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{alive: true}, &fakeCommitter{}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := newQuiescer(p, c).Quiesce(ctx, "u", false)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.False(t, c.invoked)
	})
}

func expectingTranscript(q liveMoveQuiescer, linkedAfter *int) liveMoveQuiescer {
	q.ExpectsTranscript = func(movespec.SessionUUID) bool { return true }
	polls := 0
	q.Transcript = func(movespec.SessionUUID) string {
		polls++
		if linkedAfter != nil && polls > *linkedAfter {
			return "/t.jsonl"
		}
		return ""
	}
	return q
}

func TestLiveMoveQuiescer_should_WaitForConversationLink_BeforeStoppingThePane(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{}, &fakeCommitter{res: movegit.CommitResult{Tip: "tip1"}}
		after := 5
		start := time.Now()
		res, err := expectingTranscript(newQuiescer(p, c), &after).Quiesce(context.Background(), "u", false)
		require.NoError(t, err)
		assert.Equal(t, "/t.jsonl", res.TranscriptPath)
		assert.False(t, res.TranscriptNotLinked)
		assert.Equal(t, "stop", p.calls[0], "the link is awaited, then the pane stops")
		assert.Less(t, time.Since(start), transcriptLinkTimeout)
		assert.Positive(t, time.Since(start), "it waited on the injected clock, not spun")
	})
}

func TestLiveMoveQuiescer_should_FlagTranscriptNotLinked_When_LinkNeverArrives(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{}, &fakeCommitter{res: movegit.CommitResult{Tip: "tip1"}}
		start := time.Now()
		res, err := expectingTranscript(newQuiescer(p, c), nil).Quiesce(context.Background(), "u", false)
		require.NoError(t, err, "the move proceeds; the fallback is reported, never silent")
		assert.True(t, res.TranscriptNotLinked)
		assert.Empty(t, res.TranscriptPath)
		assert.True(t, res.PaneDeadVerified)
		assert.GreaterOrEqual(t, time.Since(start), transcriptLinkTimeout)
	})
}

func TestLiveMoveQuiescer_should_NotWait_When_ProgramCarriesNoTranscript(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, c := &fakePane{}, &fakeCommitter{}
		q := newQuiescer(p, c)
		q.Transcript = func(movespec.SessionUUID) string { return "" }
		q.ExpectsTranscript = func(movespec.SessionUUID) bool { return false }
		start := time.Now()
		res, err := q.Quiesce(context.Background(), "u", false)
		require.NoError(t, err)
		assert.False(t, res.TranscriptNotLinked)
		assert.Zero(t, time.Since(start))
	})
}

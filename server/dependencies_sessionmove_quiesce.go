package server

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// movePane is the process side of a quiesce, backend-neutral: it never assumes tmux.
type movePane interface {
	// Interrupt asks the agent to stop its current turn (best effort).
	Interrupt(ctx context.Context, uuid movespec.SessionUUID) error
	// Stop ends the agent process and keeps the worktree.
	Stop(ctx context.Context, uuid movespec.SessionUUID) error
	// Restart brings a stopped session back after an aborted move.
	Restart(ctx context.Context, uuid movespec.SessionUUID) error
	Alive(ctx context.Context, uuid movespec.SessionUUID) (bool, error)
	Busy(uuid movespec.SessionUUID) (busy bool, approvals []string)
}

// moveCommitter is *movegit.Git's quiesce commit.
type moveCommitter interface {
	CommitDirty(ctx context.Context, in movegit.CommitInput) (movegit.CommitResult, error)
}

var _ moveCommitter = (*movegit.Git)(nil)

const (
	paneExitTimeout      = 5 * time.Second
	paneExitPollInterval = 100 * time.Millisecond
	// transcriptLinkTimeout bounds the wait for the history linker to record the conversation id
	// of a still-running Claude session before it is stopped.
	transcriptLinkTimeout      = 10 * time.Second
	transcriptLinkPollInterval = 250 * time.Millisecond
)

// liveMoveQuiescer implements moveQuiescer: stop the pane, prove it dead, commit the work.
type liveMoveQuiescer struct {
	Pane      movePane
	Committer moveCommitter
	// Dir returns the session's active directory.
	Dir func(uuid movespec.SessionUUID) (string, bool)
	// Transcript returns the conversation file path, "" when there is none.
	Transcript func(uuid movespec.SessionUUID) string
	// ExpectsTranscript reports whether the session's program carries a conversation transcript;
	// nil means it does not.
	ExpectsTranscript func(uuid movespec.SessionUUID) bool
	// AllowSecrets is the explicit per-move override read from the move's options.
	AllowSecrets func(uuid movespec.SessionUUID) bool
}

func (q liveMoveQuiescer) Quiesce(ctx context.Context, uuid movespec.SessionUUID, interrupt bool) (sessionmove.QuiesceResult, error) {
	dir, ok := q.Dir(uuid)
	if !ok {
		return sessionmove.QuiesceResult{}, errMoveDirUnknown
	}
	if interrupt {
		// Best effort: a failed interrupt still proceeds to Stop, whose result is verified below.
		_ = q.Pane.Interrupt(ctx, uuid)
	}
	expectsTranscript := q.ExpectsTranscript != nil && q.ExpectsTranscript(uuid)
	if expectsTranscript {
		// The linker only sees a conversation while the agent runs, so wait before stopping it.
		if err := q.awaitTranscriptLink(ctx, uuid); err != nil {
			return sessionmove.QuiesceResult{}, err
		}
	}
	if err := q.Pane.Stop(ctx, uuid); err != nil {
		return sessionmove.QuiesceResult{}, fmt.Errorf("stop pane: %w", err)
	}
	if err := q.awaitPaneDead(ctx, uuid); err != nil {
		return sessionmove.QuiesceResult{}, err
	}
	res, err := q.Committer.CommitDirty(ctx, movegit.CommitInput{
		Dir: dir, Message: "stapler-squad: session move quiesce commit", AllowSecrets: q.allow(uuid),
	})
	if err != nil {
		return sessionmove.QuiesceResult{}, fmt.Errorf("quiesce commit: %w", err)
	}
	path := q.Transcript(uuid)
	return sessionmove.QuiesceResult{
		TipSHA: string(res.Tip), TranscriptPath: path, PaneDeadVerified: true,
		TranscriptNotLinked: expectsTranscript && path == "",
	}, nil
}

// awaitTranscriptLink polls until the conversation file is linked or transcriptLinkTimeout passes.
// Running out of time is not an error: the caller reports transcript_not_linked and the move
// proceeds from the handoff summary.
func (q liveMoveQuiescer) awaitTranscriptLink(ctx context.Context, uuid movespec.SessionUUID) error {
	deadline := time.NewTimer(transcriptLinkTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(transcriptLinkPollInterval)
	defer tick.Stop()
	for q.Transcript(uuid) == "" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return nil
		case <-tick.C:
		}
	}
	return nil
}

// awaitPaneDead polls until the pane process is gone: Stop returns before the process has exited
// (observed ~216 ms live), so a single immediate check always aborted the move.
func (q liveMoveQuiescer) awaitPaneDead(ctx context.Context, uuid movespec.SessionUUID) error {
	deadline := time.NewTimer(paneExitTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(paneExitPollInterval)
	defer tick.Stop()
	for {
		alive, err := q.Pane.Alive(ctx, uuid)
		if err != nil {
			return fmt.Errorf("verify pane dead: %w", err)
		}
		if !alive {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return sessionmove.ErrPaneAlive
		case <-tick.C:
		}
	}
}

func (q liveMoveQuiescer) allow(uuid movespec.SessionUUID) bool {
	return q.AllowSecrets != nil && q.AllowSecrets(uuid)
}

func (q liveMoveQuiescer) Resume(ctx context.Context, uuid movespec.SessionUUID) error {
	return q.Pane.Restart(ctx, uuid)
}

func (q liveMoveQuiescer) PaneAlive(ctx context.Context, uuid movespec.SessionUUID) (bool, error) {
	return q.Pane.Alive(ctx, uuid)
}

func (q liveMoveQuiescer) Busy(uuid movespec.SessionUUID) (bool, []string) { return q.Pane.Busy(uuid) }

var _ moveQuiescer = liveMoveQuiescer{}

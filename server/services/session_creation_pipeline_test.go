package services

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/repopath"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/sessioncreate"
	"github.com/tstapler/stapler-squad/session/importer"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// pipelineEventuallyTimeout is the BASE bound every wait.RequireEventually
// below uses while waiting for the background resolution pipeline to reach a
// terminal state. These tests spawn a real tmux session as part of that
// pipeline, so completion time depends on OS process-scheduling latency, not
// just in-process work -- a fixed 2-3s window flaked under concurrent
// test-suite load (confirmed: the same tests always pass in isolation, and
// the pipeline never actually fails to converge, just takes longer than 2-3s
// when many other tests are also spawning real tmux sessions at once).
// wait.RequireEventually scales this base value by measured machine load
// (wait.ScaleTimeout) instead of relying on a single hand-picked constant
// generous enough for the worst case.
const pipelineEventuallyTimeout = 10 * time.Second

// TestBackgroundResolutionPipeline_should_ContinueRunning_When_RPCContextIsCanceled
// is the regression test for research/pitfalls.md §2 (Story 2.2.1): the RPC's
// own context being canceled -- e.g. the client disconnecting right after
// CreateSession returns -- must not cancel the in-progress background clone,
// since the pipeline runs against context.WithTimeout(context.WithoutCancel(rpcCtx), ...),
// never a direct derivative of rpcCtx.
func TestBackgroundResolutionPipeline_should_ContinueRunning_When_RPCContextIsCanceled(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	resolvedPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, resolvedPath)
	resolved := make(chan struct{})
	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return "", nil, ctx.Err()
		}
		defer close(resolved)
		return resolvedPath, &repopath.GitHubRef{Owner: "acme", Repo: "widgets", Branch: "main"}, nil
	}

	rpcCtx, rpcCancel := context.WithCancel(context.Background())
	resp, err := fix.svc.CreateSession(rpcCtx, connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-rpc-ctx-canceled",
		Path:  "https://github.com/acme/widgets",
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	// Simulate the client disconnecting immediately after the RPC returns.
	rpcCancel()

	select {
	case <-resolved:
		// The deferred clone ran to completion despite the RPC context above
		// already being canceled -- exactly the property this test exists to
		// verify.
	case <-time.After(2 * time.Second):
		t.Fatal("background resolution pipeline did not continue running after the RPC context was canceled")
	}

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "pipeline must still reach Active after the RPC context cancellation")
}

// TestBackgroundResolutionPipeline_should_WriteFailed_When_ResolutionExceedsTimeout
// covers Story 2.2.1's other acceptance criterion: once the Background
// Resolution Context's own timeout elapses, the pipeline's context is done,
// any in-flight resolution call observes ctx.Done(), and the pipeline makes a
// terminal Failed write rather than hanging forever.
func TestBackgroundResolutionPipeline_should_WriteFailed_When_ResolutionExceedsTimeout(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	fix.svc.creationResolutionTimeout = 50 * time.Millisecond

	sawTimeout := make(chan struct{})
	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		<-ctx.Done()
		close(sawTimeout)
		return "", nil, ctx.Err()
	}

	resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-resolution-timeout",
		Path:  "https://github.com/acme/widgets",
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	select {
	case <-sawTimeout:
	case <-time.After(2 * time.Second):
		t.Fatal("githubResolver's context never became Done within creationResolutionTimeout")
	}

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Failed
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "a resolution that exceeds the Background Resolution Context's timeout must produce a terminal Failed write")

	inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
	require.NotNil(t, inst)
	assert.Equal(t, "GitHubResolutionError", inst.FailureReason())
}

// TestBackgroundResolutionPipeline_should_PublishProgressPerPhase_When_GithubURLSession
// covers Story 2.2.2's acceptance criterion: a GitHub-URL session's pipeline
// transitions through every named Creation Phase, in order, each backed by a
// SessionUpdatedEvent{"creation_progress"} publish.
//
// Phase text is captured via creationPhaseHook (a test-only seam), not by
// re-reading the live session.Instance.CreationProgress field off a
// subsequently-received eventBus event -- the pipeline's own goroutine can
// race ahead to a later phase (or terminal completion, clearing the field to
// "") before a slower test consumer goroutine gets scheduled to dequeue and
// read an earlier event, which would make an event-bus-only version of this
// test flaky by construction.
func TestBackgroundResolutionPipeline_should_PublishProgressPerPhase_When_GithubURLSession(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	resolvedPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, resolvedPath)
	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		return resolvedPath, &repopath.GitHubRef{Owner: "acme", Repo: "widgets", Branch: "main"}, nil
	}

	var mu sync.Mutex
	var phases []string
	fix.svc.creationPhaseHook = func(msg string) {
		mu.Lock()
		phases = append(phases, msg)
		mu.Unlock()
	}

	resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-progress-phases",
		Path:  "https://github.com/acme/widgets",
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 20*time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{
		"Resolving GitHub URL...",
		"Cloning repository...",
		"Resolving defaults...",
		"Setting up worktree...",
		"Starting session...",
	}, phases)
}

// TestBackgroundResolutionPipeline_should_CompleteWithoutNetworkIO_When_PlainDirectorySession
// covers Story 2.2.2's third acceptance criterion: a plain directory session
// (no GitHub URL) never calls the network-resolving githubResolver and
// completes in low-single-digit milliseconds.
func TestBackgroundResolutionPipeline_should_CompleteWithoutNetworkIO_When_PlainDirectorySession(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	var resolverCalled atomic.Bool
	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		resolverCalled.Store(true)
		return "", nil, fmt.Errorf("githubResolver must not be called for a plain directory session")
	}

	resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-plain-directory",
		Path:  t.TempDir(),
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 5*time.Millisecond)

	assert.False(t, resolverCalled.Load(), "githubResolver must never be invoked for a plain directory session")
}

// BenchmarkBackgroundResolutionPipeline_PlainDirectorySession tracks how long
// a plain-directory (no GitHub URL) session takes to reach Active. This used
// to be a 3s assert.Less bound embedded in the correctness test above --
// under load-average contention that timing threshold is inherently noisy
// (see BUG-092/BUG-104), so it doesn't belong in a pass/fail correctness
// assertion. The actual correctness invariant (githubResolver never called)
// is still asserted above; this benchmark exists purely to let a human
// compare wall-clock numbers across runs, e.g. to catch a real regression
// that reintroduces network I/O into this path.
func BenchmarkBackgroundResolutionPipeline_PlainDirectorySession(b *testing.B) {
	for i := 0; i < b.N; i++ {
		fix := setupForkTestFixture(b)

		resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
			Title: fmt.Sprintf("epic22-plain-directory-bench-%d", i),
			Path:  b.TempDir(),
		}))
		if err != nil {
			b.Fatalf("CreateSession: %v", err)
		}

		if err := wait.WaitForCondition(func() bool {
			inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
			return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
		}, wait.WaitConfig{Timeout: wait.SlowTimeout, PollInterval: time.Millisecond, Description: "session Active"}); err != nil {
			b.Fatalf("session never became Active: %v", err)
		}

		destroyCreatedSession(b, fix.svc, resp.Msg.Session.Id)
		fix.cleanup()
	}
}

// TestBackgroundResolutionPipeline_should_WriteFailedAndNotCrashProcess_When_PhaseFuncPanics
// covers Task 2.2.2d: a panic inside any phase of the pipeline goroutine must
// be recovered, logged, and turned into a terminal Failed write -- not an
// unrecovered panic that would crash the whole process (this test's own
// survival to its final assertion is part of that proof).
func TestBackgroundResolutionPipeline_should_WriteFailedAndNotCrashProcess_When_PhaseFuncPanics(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		panic("simulated phase panic")
	}

	resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-phase-panic",
		Path:  "https://github.com/acme/widgets",
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Failed
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "a panic inside the pipeline must be recovered into a terminal Failed write")

	// The process (and this test) is still running to check this at all --
	// the panic did not crash it.
	inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
	require.NotNil(t, inst)
	assert.Equal(t, "StartupError", inst.FailureReason())
}

// TestBackgroundResolutionPipeline_should_TransitionToActive_When_ResolutionSucceeds
// covers Story 2.2.3's happy path: a successful pipeline run commits a terminal
// Active write (with no failure reason) via commitTerminalStatus, carrying the
// resolved GitHub path/branch through to the final instance state.
func TestBackgroundResolutionPipeline_should_TransitionToActive_When_ResolutionSucceeds(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	resolvedPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, resolvedPath)
	fix.svc.githubResolver = func(ctx context.Context, input string, enterpriseHosts []string) (string, *repopath.GitHubRef, error) {
		return resolvedPath, &repopath.GitHubRef{Owner: "acme", Repo: "widgets", Branch: "feature-x"}, nil
	}

	resp, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title: "epic22-resolution-success",
		Path:  "https://github.com/acme/widgets",
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, resp.Msg.Session.Id) })

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 20*time.Millisecond)

	inst := fix.svc.FindLiveInstance(resp.Msg.Session.Id)
	require.NotNil(t, inst)
	assert.Empty(t, inst.FailureReason())
	// Read via Snapshot(), not the raw Path/Branch fields directly -- those
	// are actor-owned and can still be concurrently touched by the
	// session driver/controller goroutines Start() wires up even after
	// Status reads Active (caught by -race).
	snap := inst.Snapshot()
	assert.Equal(t, resolvedPath, snap.Path)
	assert.Equal(t, "feature-x", snap.Branch)

	// In-memory Active can precede the pipeline's durable terminal write (Start() flips it
	// first), so wait on the persisted row itself.
	stableID := inst.GetStableID()
	wait.RequireEventually(t, func() bool {
		loaded, err := fix.storage.LoadInstances()
		if err != nil {
			return false
		}
		for _, l := range loaded {
			if l.GetStableID() == stableID {
				return l.Status == domain.Active
			}
		}
		return false
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "persisted row must reflect the terminal Active write")
}

// TestBackgroundResolutionPipeline_should_SkipTerminalWrite_When_EpochAlreadyBumped
// covers Story 2.2.3's fencing acceptance criterion: if the captured epoch a
// pipeline invocation presents no longer matches the persisted row's
// creation_epoch (as if a cancel/retry had already bumped it, per ADR-002),
// the pipeline's terminal write must be a silent no-op -- no in-memory state
// change. Presents a deliberately stale epoch directly to
// runBackgroundResolutionPipeline (white-box, same package) rather than
// exercising a live epoch-bump, mirroring
// TestUpdateInstanceIfEpoch_should_ReturnFalse_When_EpochIsStale's technique:
// a freshly-created row's persisted creation_epoch defaults to 0, so any
// non-zero captured epoch reproduces "already superseded" without needing
// Epic 3.2's not-yet-implemented Cancel RPC to actually bump it.
func TestBackgroundResolutionPipeline_should_SkipTerminalWrite_When_EpochAlreadyBumped(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	dir := t.TempDir()
	instance, err := importer.CreateManagedInstance(context.Background(), importer.CreateManagedInstanceParams{
		Options: instance.InstanceOptions{
			Title:            "epic22-stale-epoch",
			Path:             dir,
			Program:          "claude",
			SessionType:      domain.SessionTypeDirectory,
			TmuxServerSocket: fix.svc.testTmuxServerSocket,
		},
		Storage: fix.storage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, instance.GetStableID()) })
	svctest.StopSessionDriverOnCleanup(t, instance)

	fix.svc.creator().RunResolutionPipeline(context.Background(), sessioncreate.PipelineParams{
		Instance: instance,
		Epoch:    1, // stale: the persisted row's creation_epoch defaults to 0
		Title:    instance.Title,
		RootDir:  instance.GetEffectiveRootDir(),
	})

	assert.Equal(t, domain.Creating, domain.Status(instance.GetStatus()),
		"in-memory status must be untouched when the pipeline's captured epoch is already stale")

	loaded, err := fix.storage.LoadInstances()
	require.NoError(t, err)
	found := false
	for _, l := range loaded {
		if l.GetStableID() == instance.GetStableID() {
			found = true
			assert.Equal(t, domain.Creating, l.Status,
				"persisted row must be unchanged when the pipeline's captured epoch is already stale")
		}
	}
	assert.True(t, found)
}

// TestCreateSession_should_PublishExactlyOneTerminalEvent_When_CancelRacesSuccess
// is Task 2.2.3c's explicit race test (research/pitfalls.md §4): a cancel-path
// terminal write and a success-path terminal write, racing for the same
// instance/epoch, must let exactly one terminal SessionUpdatedEvent publish --
// commitTerminalStatus's durable-write-then-in-memory-CAS ordering (ADR-002)
// is what this test's outcome depends on.
//
// Deliberately exercises commitTerminalStatus directly (both racers, each
// publishing on its own win exactly as the pipeline's terminal() closure
// does) against a plain addCreatingSession fixture, rather than racing a live
// CreateSession pipeline's real p.instance.Start(true) call: Start() contains
// its own pre-existing, epoch-unaware transitionTo(Active) side effect
// (session/instance.go's startLocked) that fires unconditionally once
// worktree/tmux setup succeeds -- entirely independent of, and not
// synchronized against, the epoch-fenced commitTerminalStatus mechanism this
// test exists to verify. Racing a real Start() call would make this test's
// outcome depend on that unrelated, out-of-scope interaction (which
// Instance.Start() callers everywhere else rely on) rather than on the
// specific guarantee Epic 2.2/1.2 introduced. commitTerminalStatus is exactly
// the shared primitive both the pipeline's real success path and Epic 3.2's
// (not-yet-implemented) Cancel RPC will call, so exercising it directly here
// is a faithful, deterministic test of the guarantee itself.
//
// Run with `go test -race -count=50 -run
// TestCreateSession_should_PublishExactlyOneTerminalEvent_When_CancelRacesSuccess`
// per validation.md.
func TestCreateSession_should_PublishExactlyOneTerminalEvent_When_CancelRacesSuccess(t *testing.T) {
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(16)
	t.Cleanup(bus.Close)
	svc := NewSessionService(storage, bus)
	t.Cleanup(svc.Shutdown)

	title := fmt.Sprintf("epic22-cancel-race-%d", time.Now().UnixNano())
	inst := addCreatingSession(t, storage, title, title)
	// Actor-backed (matching every real production instance, which is always
	// constructed via NewLiveInstance): TryForceStatusIfEpoch's Status read
	// ahead of its i.mu-guarded write is only race-free when the actor
	// mailbox serializes concurrent callers onto one goroutine -- see
	// sendSyncErr's doc comment ("If liveInstance is nil ... fn runs
	// directly on the calling goroutine without locking"), and
	// TestTryForceStatusIfEpoch_should_ProduceExactlyOneWinner_When_CalledConcurrently
	// (session/instance_epoch_test.go) for the same requirement on the
	// lower-level primitive this test races at the commitTerminalStatus layer.
	li := instance.NewLiveInstance(inst)
	defer li.Stop()

	ch, _ := bus.Subscribe(context.Background())

	var wg sync.WaitGroup
	results := make([]bool, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		results[0] = sessioncreate.CommitTerminalStatus(context.Background(), storage, inst, 0, domain.Active, "")
		if results[0] {
			bus.Publish(events.NewSessionUpdatedEvent(inst, []string{"status", "creation_progress"}))
		}
	}()
	go func() {
		defer wg.Done()
		results[1] = sessioncreate.CommitTerminalStatus(context.Background(), storage, inst, 0, domain.Failed, "Cancelled")
		if results[1] {
			bus.Publish(events.NewSessionUpdatedEvent(inst, []string{"status", "creation_progress"}))
		}
	}()
	wg.Wait()

	assert.NotEqual(t, results[0], results[1], "exactly one of the two racing terminal writes must apply")

	terminalCount := 0
	timeout := time.After(500 * time.Millisecond)
drain:
	for {
		select {
		case ev := <-ch:
			for _, f := range ev.UpdatedFields {
				if f == "status" {
					terminalCount++
					break
				}
			}
		case <-timeout:
			break drain
		}
	}

	assert.Equal(t, 1, terminalCount, "exactly one terminal SessionUpdatedEvent must publish under a cancel/success race")
}

// TestBackgroundResolutionPipeline_should_TargetWorktreeDir_When_InjectingHookConfig
// is worktree-envvars-hijack Epic 4.2's regression test for Epic 2's
// stale-instanceRootDir fix (sessioncreate/pipeline.go:284): a plain
// SessionTypeNewWorktree session's instanceRootDir must be re-derived AFTER
// Start() completes worktree creation, or InjectHookConfig below writes
// .claude/settings.local.json into the stale, pre-Start() root (the bare
// repo) instead of the session's real worktree directory -- clobbering
// whatever sibling session already owns that shared repo root's hook config.
func TestBackgroundResolutionPipeline_should_TargetWorktreeDir_When_InjectingHookConfig(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)

	instance, err := importer.CreateManagedInstance(context.Background(), importer.CreateManagedInstanceParams{
		Options: instance.InstanceOptions{
			Title:            "epic42-hook-config-worktree",
			Path:             repoDir,
			Program:          "sh",
			SessionType:      domain.SessionTypeNewWorktree,
			Branch:           "feature-hook-test",
			TmuxServerSocket: fix.svc.testTmuxServerSocket,
		},
		Storage: fix.storage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, instance.GetStableID()) })
	svctest.StopSessionDriverOnCleanup(t, instance)

	fix.svc.creator().RunResolutionPipeline(context.Background(), sessioncreate.PipelineParams{
		Instance: instance,
		Epoch:    instance.CreationEpoch(),
		Title:    instance.Title,
		RootDir:  instance.GetEffectiveRootDir(),
	})

	wait.RequireEventually(t, func() bool {
		return domain.Status(instance.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "pipeline must reach Active for a plain SessionTypeNewWorktree session")

	worktreeDir := instance.Workspace().WorktreeDir
	require.NotEmpty(t, worktreeDir, "a successful SessionTypeNewWorktree session must resolve a real worktree directory")
	assert.NotEqual(t, repoDir, worktreeDir, "the worktree directory must be distinct from the bare repo root")

	assert.FileExists(t, filepath.Join(worktreeDir, ".claude", "settings.local.json"),
		"hook config must be injected into the resolved worktree directory")
	assert.NoFileExists(t, filepath.Join(repoDir, ".claude", "settings.local.json"),
		"hook config must never be written into the bare repo root a sibling session might share")
}

// TestSessionCreationPipeline_should_FailWithDirectoryCollision_When_WorktreeCollidesWithLiveSibling
// is worktree-envvars-hijack Epic 4.5's end-to-end regression test: it proves
// SessionService.wireCallbacks actually wires Instance.SetPreSpawnCollisionGuard
// before every Start() call in production, not just that the guard's own logic
// works in isolation (Epic 4.4, session package). Session A is a real, live
// Directory-mode session (created via the full CreateSession RPC, so it gets a
// genuine tmux pane and is registered with the ReviewQueuePoller the guard
// closure reads). Session B is a SessionTypeExistingWorktree instance forced,
// via its ExistingWorktree option, to attach to session A's exact real
// directory -- SessionTypeExistingWorktree is used (not SessionTypeNewWorktree)
// specifically because startLocked's real, I/O-performing gitManager.Setup()
// call only runs when SessionType != SessionTypeExistingWorktree, so no second
// real worktree needs to be created to force this collision; reusing session
// A's own repo directory as B's ExistingWorktree target (rather than a
// SetGitWorktree-forced path) is required because startLocked's firstTimeSetup
// branch unconditionally calls finishFirstTimeSetup -> setupFirstTimeWorktree
// for a first-time Start(true), which for SessionTypeExistingWorktree performs
// its own real (but read-only) git.NewGitWorktreeFromExisting discovery against
// Options.ExistingWorktree and would silently overwrite any gitManager set by
// SetGitWorktree beforehand.
func TestSessionCreationPipeline_should_FailWithDirectoryCollision_When_WorktreeCollidesWithLiveSibling(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)

	// Session A: a real, live Directory-mode session at repoDir, created via
	// the full CreateSession RPC (mirroring ModeIsRestart/Story 4.1.1's
	// technique of exercising the real pipeline rather than a hand-built
	// struct) so it has a genuine tmux pane and is registered with
	// fix.svc's ReviewQueuePoller -- the exact data source
	// OtherLiveSessionInsideWorktree reads.
	respA, err := fix.svc.CreateSession(context.Background(), connect.NewRequest(&sessionv1.CreateSessionRequest{
		Title:       "epic45-collision-sibling",
		Path:        repoDir,
		Program:     "sh",
		SessionType: sessionv1.SessionType_SESSION_TYPE_DIRECTORY,
	}))
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, respA.Msg.Session.Id) })

	wait.RequireEventually(t, func() bool {
		inst := fix.svc.FindLiveInstance(respA.Msg.Session.Id)
		return inst != nil && domain.Status(inst.GetStatus()) == domain.Active
	}, pipelineEventuallyTimeout, 20*time.Millisecond, "session A must reach Active before the collision attempt")

	sessionA := fix.svc.FindLiveInstance(respA.Msg.Session.Id)
	require.NotNil(t, sessionA)
	collisionPath := sessionA.Workspace().ActiveDir
	require.Equal(t, repoDir, collisionPath)
	require.True(t, sessionA.Terminal().IsBackendProcessAlive(), "session A must have a genuinely live backend process for the guard to detect")

	// Session B: forced to resolve to the identical, already-live directory.
	instanceB, err := importer.CreateManagedInstance(context.Background(), importer.CreateManagedInstanceParams{
		Options: instance.InstanceOptions{
			Title:            "epic45-collision-target",
			Path:             repoDir,
			Program:          "sh",
			SessionType:      domain.SessionTypeExistingWorktree,
			ExistingWorktree: collisionPath,
			TmuxServerSocket: fix.svc.testTmuxServerSocket,
		},
		Storage: fix.storage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { destroyCreatedSession(t, fix.svc, instanceB.GetStableID()) })

	fix.svc.creator().RunResolutionPipeline(context.Background(), sessioncreate.PipelineParams{
		Instance: instanceB,
		Epoch:    instanceB.CreationEpoch(),
		Title:    instanceB.Title,
		RootDir:  instanceB.GetEffectiveRootDir(),
	})

	require.Equal(t, domain.Failed, domain.Status(instanceB.GetStatus()),
		"session B must fail, not silently spawn into session A's already-occupied directory")
	// "DirectoryCollision" is sessioncreate/pipeline.go's classification for
	// errors.Is(startErr, session.ErrDirectoryCollision) (its only source) --
	// asserting on it here is the integration-level proof that Start()'s
	// error actually wrapped that sentinel and was correctly classified by
	// the pipeline's failure branch.
	assert.Equal(t, "DirectoryCollision", instanceB.FailureReason())
	assert.False(t, instanceB.Terminal().IsBackendProcessAlive(),
		"no tmux/process may ever be spawned for the instance the collision guard refused")

	loaded, err := fix.storage.LoadInstances()
	require.NoError(t, err)
	found := false
	for _, l := range loaded {
		if l.GetStableID() == instanceB.GetStableID() {
			found = true
			assert.Equal(t, domain.Failed, l.Status, "persisted row must reflect the classified Failed/DirectoryCollision outcome")
		}
	}
	assert.True(t, found)

	// Session A's own state must be completely unaffected by B's refused spawn.
	assert.Equal(t, domain.Active, domain.Status(sessionA.GetStatus()))
	assert.Equal(t, collisionPath, sessionA.Workspace().ActiveDir)
	assert.True(t, sessionA.Terminal().IsBackendProcessAlive(), "session A's real tmux pane must still be alive after B's refused spawn")
}

// TestCreateSession_should_AllowOnlyOneWinner_When_ConcurrentRequestsTargetSameWorktreePath
// is worktree-envvars-hijack Epic 4.6's concurrency regression test for Task
// 3.3.2c's TOCTOU fix: two goroutines racing runBackgroundResolutionPipeline
// for the same SessionTypeExistingWorktree path must produce exactly one
// Active winner and one Failed/DirectoryCollision loser -- never both Active
// (two live tmux panes/claude processes sharing one worktree, the exact bug
// this epic exists to close) and never both Failed (the reservation leaking
// and blocking a legitimate solo creation). Both instances target the same
// repo's own directory (not a second, separately created worktree) as their
// ExistingWorktree path -- an identical, non-timestamped, real git-repo path,
// exactly the shape Story 3.3.2's own AC names as most reachable -- released
// simultaneously via a shared start channel to maximize the chance both
// goroutines reach SessionService.wireCallbacks's worktreeSpawnReservation
// closure's shared inFlightWorktreeSpawns sync.Map concurrently. Run with
// `go test -race` per validation.md to also confirm that sync.Map claim/
// release has no data race.
func TestCreateSession_should_AllowOnlyOneWinner_When_ConcurrentRequestsTargetSameWorktreePath(t *testing.T) {
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)

	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)

	newContender := func(title string) *instance.Instance {
		t.Helper()
		inst, err := importer.CreateManagedInstance(context.Background(), importer.CreateManagedInstanceParams{
			Options: instance.InstanceOptions{
				Title:            title,
				Path:             repoDir,
				Program:          "sh",
				SessionType:      domain.SessionTypeExistingWorktree,
				ExistingWorktree: repoDir,
				TmuxServerSocket: fix.svc.testTmuxServerSocket,
			},
			Storage: fix.storage,
		})
		require.NoError(t, err)
		t.Cleanup(func() { destroyCreatedSession(t, fix.svc, inst.GetStableID()) })
		svctest.StopSessionDriverOnCleanup(t, inst)
		return inst
	}

	instA := newContender("epic46-concurrent-a")
	instB := newContender("epic46-concurrent-b")

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	for _, inst := range []*instance.Instance{instA, instB} {
		inst := inst
		go func() {
			defer wg.Done()
			<-start
			fix.svc.creator().RunResolutionPipeline(context.Background(), sessioncreate.PipelineParams{
				Instance: inst,
				Epoch:    inst.CreationEpoch(),
				Title:    inst.Title,
				RootDir:  inst.GetEffectiveRootDir(),
			})
		}()
	}
	close(start)
	wg.Wait()

	results := map[domain.Status]int{}
	var failureReasons []string
	for _, inst := range []*instance.Instance{instA, instB} {
		status := domain.Status(inst.GetStatus())
		results[status]++
		if status == domain.Failed {
			failureReasons = append(failureReasons, inst.FailureReason())
		}
	}

	require.Equal(t, 1, results[domain.Active], "exactly one contender must reach Active; observed=%v", results)
	require.Equal(t, 1, results[domain.Failed], "exactly one contender must reach Failed; observed=%v", results)
	assert.Equal(t, []string{"DirectoryCollision"}, failureReasons,
		"the loser must be classified as DirectoryCollision, not a generic StartupError")
}

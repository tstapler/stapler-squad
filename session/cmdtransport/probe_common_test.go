package cmdtransport

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

var errNotFound = errors.New("exit status 127")

// fakeRemote answers the probe's commands from a set of present tools and dirs.
type fakeRemote struct {
	mu      sync.Mutex
	present map[string]bool
	dirs    map[string]bool
	calls   []string
}

func newFakeRemote(tools ...string) *fakeRemote {
	f := &fakeRemote{present: map[string]bool{}, dirs: map[string]bool{"/work": true}}
	for _, t := range tools {
		f.present[t] = true
	}
	return f
}

func allTools() []string {
	return []string{"git", "tmux", "sh", "base64", "mktemp", "socat", "timeout"}
}

func (f *fakeRemote) with(tools ...string) *fakeRemote {
	for _, t := range tools {
		f.present[t] = true
	}
	return f
}

func (f *fakeRemote) without(tools ...string) *fakeRemote {
	for _, t := range tools {
		delete(f.present, t)
	}
	return f
}

func (f *fakeRemote) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	switch name {
	case "git", "tmux":
		return nil, f.need(name)
	case "test":
		if f.dirs[args[1]] {
			return nil, nil
		}
		return nil, errNotFound
	case "sh":
		if !f.present["sh"] {
			return nil, errNotFound
		}
		if len(args) == 4 { // -c 'command -v "$1"' _ tool
			return nil, f.need(args[3])
		}
		if len(args) == 2 && strings.Contains(args[1], "nc -h") { // the nc -U capability probe
			return nil, f.need("nc-unix")
		}
		return nil, nil
	}
	return nil, errNotFound
}

func (f *fakeRemote) need(tool string) error {
	if f.present[tool] {
		return nil
	}
	return errNotFound
}

func (f *fakeRemote) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func runShared(t *testing.T, r ProbeRunner) remotespec.ProbeReport {
	t.Helper()
	report, err := RunSharedSteps(context.Background(), r, SharedProbeOptions{BasePath: "/work"})
	require.NoError(t, err)
	return report
}

func stepOf(t *testing.T, rep remotespec.ProbeReport, id remotespec.ProbeStepID) remotespec.ProbeStep {
	t.Helper()
	s, ok := rep.Step(id)
	require.True(t, ok, "step %s missing", id)
	return s
}

func TestSharedSteps_should_FailTmuxGitNamingGit_When_FakeRunnerLacksGit(t *testing.T) {
	t.Parallel()
	rep := runShared(t, newFakeRemote(allTools()...).without("git"))
	s := stepOf(t, rep, remotespec.StepTmuxGit)
	assert.Equal(t, remotespec.OutcomeFail, s.Outcome)
	assert.Equal(t, "not found on the remote: git", s.Cause)
	assert.True(t, rep.Failed())
}

func TestSharedSteps_should_FailTmuxGitNamingTmux_When_FakeRunnerLacksTmux(t *testing.T) {
	t.Parallel()
	s := stepOf(t, runShared(t, newFakeRemote(allTools()...).without("tmux")), remotespec.StepTmuxGit)
	assert.Equal(t, remotespec.OutcomeFail, s.Outcome)
	assert.Equal(t, "not found on the remote: tmux", s.Cause)
}

func TestSharedSteps_should_FailBasePath_When_PathMissing(t *testing.T) {
	t.Parallel()
	rep, err := RunSharedSteps(context.Background(), newFakeRemote(allTools()...), SharedProbeOptions{BasePath: "/nope"})
	require.NoError(t, err)
	s := stepOf(t, rep, remotespec.StepBasePath)
	assert.Equal(t, remotespec.OutcomeFail, s.Outcome)
	assert.Contains(t, s.Cause, "/nope")
}

func TestSharedSteps_should_SkipBasePath_When_NoneConfigured(t *testing.T) {
	t.Parallel()
	rep, err := RunSharedSteps(context.Background(), newFakeRemote(allTools()...), SharedProbeOptions{})
	require.NoError(t, err)
	assert.Equal(t, remotespec.OutcomeSkipped, stepOf(t, rep, remotespec.StepBasePath).Outcome)
}

func TestShellToolsStep_should_FailWithoutShAndWarnForBase64OrMktemp_When_RunnerLacksThem(t *testing.T) {
	t.Parallel()
	t.Run("no sh is a blocking failure and approvals is skipped", func(t *testing.T) {
		t.Parallel()
		rep := runShared(t, newFakeRemote(allTools()...).without("sh"))
		assert.Equal(t, remotespec.OutcomeFail, stepOf(t, rep, remotespec.StepShellTools).Outcome)
		assert.True(t, rep.Failed())
		assert.Equal(t, remotespec.OutcomeSkipped, stepOf(t, rep, remotespec.StepApprovals).Outcome)
	})
	for _, tool := range []string{"base64", "mktemp"} {
		t.Run("missing "+tool+" warns naming it", func(t *testing.T) {
			t.Parallel()
			rep := runShared(t, newFakeRemote(allTools()...).without(tool))
			s := stepOf(t, rep, remotespec.StepShellTools)
			assert.Equal(t, remotespec.OutcomeWarn, s.Outcome)
			assert.Contains(t, s.Cause, tool)
			assert.False(t, rep.Failed(), "a warning does not fail the probe")
		})
	}
}

func TestApprovalsStep_should_WarnNamingTool_When_SocatOrTimeoutMissing(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"socat", "timeout"} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			s := stepOf(t, runShared(t, newFakeRemote(allTools()...).without(tool)), remotespec.StepApprovals)
			assert.Equal(t, remotespec.OutcomeWarn, s.Outcome)
			assert.Contains(t, s.Cause, tool)
		})
	}
}

func TestApprovalsStep_should_Pass_When_SocatMissingButNcCanListenOnUnixSocket(t *testing.T) {
	t.Parallel()
	s := stepOf(t, runShared(t, newFakeRemote(allTools()...).without("socat").with("nc-unix")), remotespec.StepApprovals)
	assert.Equal(t, remotespec.OutcomePass, s.Outcome, s.Cause)
}

func TestApprovalsStep_should_WarnNamingBothRelays_When_NeitherSocatNorUnixNcPresent(t *testing.T) {
	t.Parallel()
	s := stepOf(t, runShared(t, newFakeRemote(allTools()...).without("socat")), remotespec.StepApprovals)
	assert.Equal(t, remotespec.OutcomeWarn, s.Outcome)
	assert.Contains(t, s.Cause, "socat")
	assert.Contains(t, s.Cause, "nc")
}

func TestSharedSteps_should_PassInOrder_When_RemoteHasEverything(t *testing.T) {
	t.Parallel()
	rep := runShared(t, newFakeRemote(allTools()...))
	ids := make([]remotespec.ProbeStepID, 0, len(rep.Steps))
	for _, s := range rep.Steps {
		ids = append(ids, s.ID)
		assert.Equal(t, remotespec.OutcomePass, s.Outcome, s.ID)
	}
	assert.Equal(t, []remotespec.ProbeStepID{
		remotespec.StepTmuxGit, remotespec.StepBasePath, remotespec.StepShellTools, remotespec.StepApprovals,
	}, ids)
}

// blockingRunner signals when a command starts, then blocks until ctx is done or release closes.
type blockingRunner struct {
	started chan struct{}
	release chan struct{}
	calls   int
	mu      sync.Mutex
}

func newBlockingRunner(t *testing.T) *blockingRunner {
	t.Helper()
	b := &blockingRunner{started: make(chan struct{}, 16), release: make(chan struct{})}
	t.Cleanup(func() { close(b.release) })
	return b
}

func (b *blockingRunner) Run(ctx context.Context, _, _ string, _ ...string) ([]byte, error) {
	b.mu.Lock()
	b.calls++
	b.mu.Unlock()
	b.started <- struct{}{}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-b.release:
		return nil, errNotFound
	}
}

func (b *blockingRunner) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

func TestSharedSteps_should_ReturnPromptlyAndRunNoLaterStep_When_CtxCancelledMidProbe(t *testing.T) {
	t.Parallel()
	b := newBlockingRunner(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		rep remotespec.ProbeReport
		err error
	}
	out := make(chan result, 1)
	go func() {
		rep, err := RunSharedSteps(ctx, b, SharedProbeOptions{BasePath: "/work", Clock: newFakeClock()})
		out <- result{rep, err}
	}()

	<-b.started
	cancel()
	select {
	case r := <-out:
		require.ErrorIs(t, r.err, context.Canceled)
		require.Len(t, r.rep.Steps, 4)
		for _, s := range r.rep.Steps {
			assert.Equal(t, remotespec.OutcomeSkipped, s.Outcome, s.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("probe did not return after ctx cancel")
	}
	assert.Equal(t, 1, b.callCount(), "no step may run after the cancel")
}

func TestSharedSteps_should_TimeOutStepAt30sOnFakeClock_When_StepNeverReturns(t *testing.T) {
	t.Parallel()
	b := newBlockingRunner(t)
	clock := newFakeClock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan remotespec.ProbeReport, 1)
	go func() {
		rep, _ := RunSharedSteps(ctx, b, SharedProbeOptions{BasePath: "/work", Clock: clock})
		out <- rep
	}()

	<-b.started
	clock.Advance(SharedStepTimeout - time.Second)
	assert.Equal(t, 1, b.callCount(), "step must still be running 1s before the timeout")
	clock.Advance(time.Second)
	<-b.started // step 2 starts only after step 1 timed out
	cancel()
	rep := <-out
	require.NotEmpty(t, rep.Steps)
	assert.Equal(t, remotespec.OutcomeFail, rep.Steps[0].Outcome)
	assert.Equal(t, "timed out after 30s", rep.Steps[0].Cause)
}

// advancingRunner passes fake time inside its first call, then hangs.
type advancingRunner struct {
	*blockingRunner
	clock *fakeClock
	first sync.Once
	by    time.Duration
}

func (a *advancingRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	a.first.Do(func() { a.clock.Advance(a.by) })
	return a.blockingRunner.Run(ctx, dir, name, args...)
}

func TestSharedSteps_should_TimeOutWholeProbeAt90s_When_StepsKeepRunning(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	a := &advancingRunner{blockingRunner: newBlockingRunner(t), clock: clock, by: 70 * time.Second}
	out := make(chan remotespec.ProbeReport, 1)
	go func() {
		rep, _ := RunSharedSteps(context.Background(), a, SharedProbeOptions{BasePath: "/work", Clock: clock})
		out <- rep
	}()

	// 70s elapsed inside the first call: step 1 timed out at 30s, step 2 is now hanging.
	<-a.started
	<-a.started
	clock.Advance(20 * time.Second) // 90s since the probe began; step 2 has only run 20s
	rep := <-out
	require.Len(t, rep.Steps, 4)
	assert.Contains(t, rep.Steps[0].Cause, "timed out after 30s")
	assert.Equal(t, remotespec.OutcomeFail, rep.Steps[1].Outcome)
	assert.Contains(t, rep.Steps[1].Cause, "probe timed out after 1m30s")
	assert.Equal(t, remotespec.OutcomeSkipped, rep.Steps[2].Outcome)
	assert.Equal(t, remotespec.OutcomeSkipped, rep.Steps[3].Outcome)
}

func TestCancelGuard_should_NotInvokeRunner_When_CtxAlreadyCancelled(t *testing.T) {
	t.Parallel()
	remote := newFakeRemote(allTools()...)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := cancelGuard{remote}.Run(ctx, "", "git", "--version")
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, remote.callCount())
}

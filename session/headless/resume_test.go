package headless

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resultStream is a stream-json transcript whose terminal line reports the
// CLI's per-session running totals (totalUSD, sessionTokens) and this call's
// own token usage (callTokens), the shape observed from claude 2.1.358.
func resultStream(totalUSD float64, sessionTokens, callTokens int) string {
	split := func(n int) []any { return []any{n / 10, n / 10, n / 10, n - 3*(n/10)} }
	args := append(append([]any{totalUSD}, split(callTokens)...), split(sessionTokens)...)
	return fmt.Sprintf(`{"type":"result","session_id":"sess-r","result":"ok","is_error":false,"total_cost_usd":%g,`+
		`"usage":{"input_tokens":%d,"output_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d},`+
		`"modelUsage":{"claude-haiku-4-5":{"inputTokens":%d,"outputTokens":%d,"cacheCreationInputTokens":%d,"cacheReadInputTokens":%d}}}`+"\n", args...)
}

type recordedCost struct {
	usd    float64
	priced bool
}

func callCost(t *testing.T, pool *Pool, systemPrompt string, opts CallOptions) (recordedCost, error) {
	t.Helper()
	var got recordedCost
	_, err := pool.CallBlocking(context.Background(), FeatureKeyCustom, systemPrompt, "hi", opts,
		func(usd float64, priced bool) { got = recordedCost{usd, priced} })
	return got, err
}

func TestPool_should_PassFirstCallModelAndSystemPrompt_When_Resuming(t *testing.T) {
	t.Parallel()
	runner := NewFakeRunner(resultStream(0.05, 100, 100), resultStream(0.07, 150, 50))
	pool := NewPoolWithRunner(PoolConfig{DefaultModel: "haiku"}, runner)

	_, err := callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)
	_, err = callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)

	assert.True(t, runner.ArgsContainSequence(1, "--resume", "sess-r"), "args: %v", runner.ArgsForCall(1))
	assert.True(t, runner.ArgsContainSequence(1, "--model", "haiku"), "args: %v", runner.ArgsForCall(1))
	assert.True(t, runner.ArgsContainSequence(1, "--system-prompt", "sys"), "args: %v", runner.ArgsForCall(1))
}

func TestPool_should_StartNewSession_When_ModelOrSystemPromptChanges(t *testing.T) {
	t.Parallel()
	runner := NewFakeRunner(resultStream(0.05, 100, 100), resultStream(0.02, 40, 40), resultStream(0.03, 40, 40))
	pool := NewPoolWithRunner(PoolConfig{DefaultModel: "haiku"}, runner)

	for _, c := range []struct{ system, model string }{{"a", ""}, {"a", "opus"}, {"b", "opus"}} {
		_, err := callCost(t, pool, c.system, CallOptions{Model: c.model})
		require.NoError(t, err)
	}

	for n := 1; n < 3; n++ {
		assert.NotContains(t, runner.ArgsForCall(n), "--resume", "call %d", n)
	}
}

func TestPool_should_RecordPerCallCost_When_Resuming(t *testing.T) {
	t.Parallel()
	runner := NewFakeRunner(resultStream(0.05, 100, 100), resultStream(0.07, 150, 50), resultStream(0.10, 210, 60))
	pool := NewPoolWithRunner(PoolConfig{}, runner)

	for _, want := range []float64{0.05, 0.02, 0.03} {
		got, err := callCost(t, pool, "sys", CallOptions{})
		require.NoError(t, err)
		assert.True(t, got.priced)
		assert.InDelta(t, want, got.usd, 1e-9)
	}
}

func TestPool_should_ReportUnpriced_When_SessionTotalWasNotRestored(t *testing.T) {
	t.Parallel()
	for name, second := range map[string]string{
		"total fell":                 resultStream(0.01, 150, 50),
		"tokens cover only the call": resultStream(0.09, 50, 50),
		"no result line":             "plain text\n",
		// Each token category counts: one short of prior + this call.
		"one token short": resultStream(0.09, 149, 50),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := NewPoolWithRunner(PoolConfig{}, NewFakeRunner(resultStream(0.05, 100, 100), second))
			_, err := callCost(t, pool, "sys", CallOptions{})
			require.NoError(t, err)

			got, _ := callCost(t, pool, "sys", CallOptions{})
			assert.False(t, got.priced)
			assert.Zero(t, got.usd)
		})
	}
}

func TestPool_should_EnforceCostCeiling_When_Resuming(t *testing.T) {
	t.Parallel()
	big := `{"type":"assistant","message":{"id":"m1","model":"claude-haiku-4-5","usage":{"output_tokens":1000000}}}` + "\n"
	runner := NewFakeRunner(resultStream(0.05, 100, 100), big+resultStream(9, 2000000, 1000000), resultStream(0.02, 40, 40))
	pool := NewPoolWithRunner(PoolConfig{}, runner)
	_, err := callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)

	got, err := callCost(t, pool, "sys", CallOptions{MaxCostUSD: 1})
	require.ErrorIs(t, err, ErrCostCeilingExceeded)
	assert.True(t, got.priced)
	assert.Greater(t, got.usd, 1.0)

	// The killed call's spend may or may not be in the session total, so start over.
	_, err = callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)
	assert.NotContains(t, strings.Join(runner.ArgsForCall(2), " "), "--resume")
}

func TestPool_should_ReportUnpriced_When_ResumesOfOneSessionOverlap(t *testing.T) {
	t.Parallel()
	pool := NewPoolWithRunner(PoolConfig{}, NewFakeRunner())
	start := pool.acquireSession(FeatureKeyCustom, "sys", "")
	pool.settle(FeatureKeyCustom, start, resultEvent{SessionID: "s", CostUSD: 0.05})
	first := pool.acquireSession(FeatureKeyCustom, "sys", "")
	second := pool.acquireSession(FeatureKeyCustom, "sys", "")

	usd, priced := pool.settle(FeatureKeyCustom, first, resultEvent{SessionID: "s", CostUSD: 0.07})
	assert.True(t, priced)
	assert.InDelta(t, 0.02, usd, 1e-9)

	usd, priced = pool.settle(FeatureKeyCustom, second, resultEvent{SessionID: "s", CostUSD: 0.08})
	assert.False(t, priced)
	assert.Zero(t, usd)
	assert.Empty(t, pool.acquireSession(FeatureKeyCustom, "sys", "").resumeID)
}

func TestPool_should_RecordCost_When_ResumedCallReportsAnError(t *testing.T) {
	t.Parallel()
	failed := `{"type":"result","session_id":"sess-r","result":"boom","is_error":true,"total_cost_usd":0.08}` + "\n"
	pool := NewPoolWithRunner(PoolConfig{}, NewFakeRunner(resultStream(0.05, 0, 0), failed))
	_, err := callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)

	got, err := callCost(t, pool, "sys", CallOptions{})
	require.ErrorContains(t, err, "boom")
	assert.True(t, got.priced)
	assert.InDelta(t, 0.03, got.usd, 1e-9)
}

func TestPool_should_StartNewSession_When_ResumedCallEndsWithoutResult(t *testing.T) {
	t.Parallel()
	runner := NewFakeRunner(resultStream(0.05, 100, 100), "partial\n", resultStream(0.02, 40, 40))
	pool := NewPoolWithRunner(PoolConfig{}, runner)
	for range 3 {
		_, _ = callCost(t, pool, "sys", CallOptions{})
	}
	assert.Contains(t, runner.ArgsForCall(1), "--resume")
	assert.NotContains(t, runner.ArgsForCall(2), "--resume")
}

// cancelOnResume cancels the caller's context as a resumed call starts and
// keeps its stdout open, so the call ends through the cancellation path.
type cancelOnResume struct {
	*FakeRunner
	cancel context.CancelFunc
}

func (r cancelOnResume) Run(ctx context.Context, args []string, stdin io.Reader) (io.ReadCloser, func() error, error) {
	stdout, stop, err := r.FakeRunner.Run(ctx, args, stdin)
	if !slices.Contains(args, "--resume") {
		return stdout, stop, err
	}
	pr, pw := io.Pipe()
	r.cancel()
	return pr, pw.Close, nil
}

func TestPool_should_StartNewSession_When_ResumedCallIsCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := cancelOnResume{NewFakeRunner(resultStream(0.05, 100, 100), "", resultStream(0.02, 40, 40)), cancel}
	pool := NewPoolWithRunner(PoolConfig{}, runner)
	_, err := callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)

	_, err = pool.CallBlocking(ctx, FeatureKeyCustom, "sys", "hi", CallOptions{}, DiscardCost)
	require.ErrorIs(t, err, context.Canceled)

	_, err = callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)
	assert.NotContains(t, runner.ArgsForCall(2), "--resume")
}

func TestPool_should_NotKeepSession_When_FirstCallReportsAnError(t *testing.T) {
	t.Parallel()
	failed := `{"type":"result","session_id":"sess-r","result":"boom","is_error":true,"total_cost_usd":0.08}` + "\n"
	runner := NewFakeRunner(failed, resultStream(0.02, 40, 40))
	pool := NewPoolWithRunner(PoolConfig{}, runner)

	got, err := callCost(t, pool, "sys", CallOptions{})
	require.Error(t, err)
	assert.Equal(t, recordedCost{0.08, true}, got)
	_, err = callCost(t, pool, "sys", CallOptions{})
	require.NoError(t, err)
	assert.NotContains(t, runner.ArgsForCall(1), "--resume")
}

func TestPool_should_KeepNewSession_When_AStaleResumeSettles(t *testing.T) {
	t.Parallel()
	pool := NewPoolWithRunner(PoolConfig{}, NewFakeRunner())
	pool.settle(FeatureKeyCustom, pool.acquireSession(FeatureKeyCustom, "a", ""), resultEvent{SessionID: "old", CostUSD: 0.05})
	stale := pool.acquireSession(FeatureKeyCustom, "a", "")
	pool.settle(FeatureKeyCustom, pool.acquireSession(FeatureKeyCustom, "b", ""), resultEvent{SessionID: "new", CostUSD: 0.01})

	_, priced := pool.settle(FeatureKeyCustom, stale, resultEvent{SessionID: "old", CostUSD: 0.07})
	assert.False(t, priced)
	assert.Equal(t, "new", pool.acquireSession(FeatureKeyCustom, "b", "").resumeID)
}

func TestPool_should_DropSession_When_SessionTotalRegresses(t *testing.T) {
	t.Parallel()
	runner := NewFakeRunner(resultStream(0.05, 100, 100), resultStream(0.01, 50, 50), resultStream(0.09, 200, 40))
	pool := NewPoolWithRunner(PoolConfig{}, runner)
	for range 3 {
		_, err := callCost(t, pool, "sys", CallOptions{})
		require.NoError(t, err)
	}
	assert.NotContains(t, runner.ArgsForCall(2), "--resume")
}

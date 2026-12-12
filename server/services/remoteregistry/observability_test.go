package remoteregistry

import (
	"bytes"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

func TestStdioProbe_should_CountProbeStepsAndProcessStarts_When_Probed(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.rc.Name = "obs-count"
	h.trustServerKey(t)
	tr, err := h.reg.Transport(h.rc.Name)
	require.NoError(t, err)
	startsBefore := MetricCount(MetricProcessStarts, "stdio", "obs-count", "ok")
	passBefore := MetricCount(MetricProbe, "stdio", string(remotespec.StepCommandRan), "pass")

	_, err = tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	assert.Greater(t, MetricCount(MetricProcessStarts, "stdio", "obs-count", "ok"), startsBefore)
	assert.Greater(t, MetricCount(MetricProbe, "stdio", string(remotespec.StepCommandRan), "pass"), passBefore)
}

func TestStdioProbe_should_CountFailedWrapperFoundStep_When_BinaryMissing(t *testing.T) {
	t.Parallel()
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.rc.Name = "obs-missing"
	h.rc.Command = []string{"/nonexistent/wrapper", "ssh", "--stdio", "{target}"}
	h.rc.Target = "dev-1"
	tr, err := h.reg.Transport(h.rc.Name)
	require.NoError(t, err)
	before := MetricCount(MetricProbe, "stdio", string(remotespec.StepWrapperFound), "fail")

	_, err = tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	assert.Greater(t, MetricCount(MetricProbe, "stdio", string(remotespec.StepWrapperFound), "fail"), before)
}

func TestRecordProbeCooldownRefusal_should_IncrementPerRemote(t *testing.T) {
	t.Parallel()
	before := MetricCount(MetricProbeCooldown, "stdio", "obs-cooldown")

	RecordProbeCooldownRefusal(remotespec.KindStdio, "obs-cooldown")

	assert.Equal(t, before+1, MetricCount(MetricProbeCooldown, "stdio", "obs-cooldown"))
	assert.Equal(t, int64(0), MetricCount(MetricProbeCooldown, "stdio", "obs-other"))
}

// syncBuffer is a log sink the test can read while wrapper-reaper goroutines still write to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Not parallel: it swaps the process-wide slog default to capture lines.
func TestCommandRemoteLogs_should_NeverContainSecretsOrTargets(t *testing.T) {
	var buf syncBuffer
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })
	const secret = "s3cr3t-token-value"
	cfg := &config.Config{Remotes: []config.RemoteConfig{{
		Name: "dev-1", Kind: "stdio", Target: "very-private-host",
		Command:        []string{"/bin/wrapper", "ssh", "--token", secret, "{target}"},
		EnvPassthrough: []string{"API_KEY"},
	}}}

	warnCommandRemotes(cfg, func(name string) (string, error) { return "/resolved/" + name, nil })

	out := buf.String()
	assert.Contains(t, out, "dev-1")
	assert.Contains(t, out, "/resolved//bin/wrapper")
	assert.NotContains(t, out, secret)
	assert.NotContains(t, out, "very-private-host")
	assert.NotContains(t, out, "--token")
}

func TestStdioProbeLog_should_NameFailedStepsOnly_When_ProbeFails(t *testing.T) {
	var buf syncBuffer
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "relay")
	h.rc.Name = "obs-log"
	h.rc.EnvPassthrough = []string{"API_KEY"}
	h.env["API_KEY"] = "s3cr3t-env-value"
	tr, err := h.reg.Transport(h.rc.Name)
	require.NoError(t, err)

	_, err = tr.(Prober).Probe(ctxT(t), "/")

	require.NoError(t, err)
	out := buf.String()
	assert.Contains(t, out, "remote probe failed")
	assert.Contains(t, out, string(remotespec.StepHostKey))
	assert.NotContains(t, out, "s3cr3t-env-value")
	assert.NotContains(t, out, stdioHelperArg)
}

// Not parallel: it swaps the process-wide slog default to capture lines.
func TestStdioWrapper_should_LogStartAndExitWithoutSecrets_When_WrapperRuns(t *testing.T) {
	var buf syncBuffer
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })
	h := newStdioHarness(t, startStdioSSHD(t, sshdOptions{}), "crash", "--token", "s3cr3t-argv-value")
	h.rc.Name = "obs-lifecycle"
	h.rc.EnvPassthrough = []string{"API_KEY"}
	h.env["API_KEY"] = "s3cr3t-env-value"
	exited := make(chan struct{}, 4)
	h.factory.onWrapperExit = func() { exited <- struct{}{} }
	tr, err := h.reg.Transport(h.rc.Name)
	require.NoError(t, err)

	_, err = tr.(Prober).Probe(ctxT(t), "/")
	require.NoError(t, err)
	select {
	case <-exited:
	case <-time.After(30 * time.Second):
		t.Fatal("wrapper never reported its exit")
	}

	out := buf.String()
	assert.Contains(t, out, "remote wrapper started")
	assert.Contains(t, out, "remote wrapper exited")
	assert.Contains(t, out, "remote=obs-lifecycle")
	assert.Contains(t, out, "kind=stdio")
	assert.Contains(t, out, "exit_code=1")
	assert.Contains(t, out, "duration=")
	assert.NotContains(t, out, "s3cr3t-argv-value")
	assert.NotContains(t, out, "s3cr3t-env-value")
	assert.NotContains(t, out, stdioHelperArg)
}

func TestWarnCommandRemotesFor_should_SkipKinds_When_NoFactoryIsRegistered(t *testing.T) {
	var buf syncBuffer
	prev := log.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { log.SetSlogDefaultForTest(prev) })
	cfg := &config.Config{Remotes: []config.RemoteConfig{{Name: "dev-1", Kind: "stdio", Command: []string{"/bin/wrapper"}}}}
	resolve := func(name string) (string, error) { return name, nil }

	warnCommandRemotesFor(cfg, resolve, func(remotespec.RemoteKind) bool { return false })
	assert.NotContains(t, buf.String(), "dev-1")

	warnCommandRemotesFor(cfg, resolve, func(remotespec.RemoteKind) bool { return true })
	assert.Contains(t, buf.String(), "dev-1")
}

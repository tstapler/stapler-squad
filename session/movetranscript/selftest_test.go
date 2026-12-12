package movetranscript

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCheckCLIVersion_should_WarnAndFallBack_When_TargetIsOlder(t *testing.T) {
	t.Parallel()
	older := CheckCLIVersion("2.1.341 (Claude Code)", "2.0.9")
	require.Equal(t, CheckWarn, older.Result)
	require.True(t, older.FallbackOlder)

	for _, tc := range []struct{ src, dst string }{{"2.1.341", "2.1.341"}, {"2.1.341", "2.2.0"}, {"2.1.341", "10.0.0"}} {
		require.Equal(t, VersionCheck{Result: CheckPass}, CheckCLIVersion(tc.src, tc.dst), "%+v", tc)
	}
	require.Equal(t, CheckWarn, CheckCLIVersion("garbage", "2.1.0").Result)
	require.False(t, CheckCLIVersion("garbage", "2.1.0").FallbackOlder)
}

func TestParseCLIVersion_should_CompareNumerically(t *testing.T) {
	t.Parallel()
	a, err := ParseCLIVersion("2.1.345 (Claude Code)")
	require.NoError(t, err)
	b, err := ParseCLIVersion("2.1.9")
	require.NoError(t, err)
	require.Equal(t, 1, a.Compare(b))
	require.Equal(t, -1, b.Compare(a))
	require.Equal(t, 0, a.Compare(a))
	require.Equal(t, "2.1.345", a.String())
	_, err = ParseCLIVersion("none")
	require.Error(t, err)
}

type fakeCLI struct {
	version  atomic.Value
	runs     atomic.Int32
	lastCWD  atomic.Value
	resumeOK bool
	layout   Layout
}

func (f *fakeCLI) readVersion(context.Context) (string, error) { return f.version.Load().(string), nil }

func (f *fakeCLI) run(_ context.Context, cwd, id string) (string, error) {
	f.runs.Add(1)
	f.lastCWD.Store(cwd)
	p, err := f.layout.TranscriptPath(cwd, id)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(p)
	if err != nil || !f.resumeOK {
		return "", errors.New("no conversation found")
	}
	return string(raw), nil
}

func newSelfTester(t *testing.T, resumeOK bool) (*SelfTester, *fakeCLI) {
	t.Helper()
	l := newLayout(t)
	f := &fakeCLI{resumeOK: resumeOK, layout: l}
	f.version.Store("2.1.345")
	return &SelfTester{
		Layout: l, ScratchBase: filepath.Join(t.TempDir(), "scratch"),
		Version: f.readVersion, Run: f.run, Now: func() time.Time { return time.Unix(1_700_000_000, 0) },
	}, f
}

func TestSelfTester_should_RunOncePerVersionAndCache_When_CalledRepeatedly(t *testing.T) {
	t.Parallel()
	st, cli := newSelfTester(t, true)
	c, err := st.Check(context.Background(), worktree)
	require.NoError(t, err)
	require.True(t, c.ResumeOK)
	require.Equal(t, "2.1.345", c.CLIVersion)
	_, err = st.Check(context.Background(), worktree)
	require.NoError(t, err)
	require.Equal(t, int32(1), cli.runs.Load(), "cached for the same CLI version")

	cli.version.Store("2.2.0")
	_, err = st.Check(context.Background(), worktree)
	require.NoError(t, err)
	require.Equal(t, int32(2), cli.runs.Load(), "a new CLI version re-runs the fixture")
}

func TestSelfTester_should_ReportResumeFailure_When_CLICannotFindConversation(t *testing.T) {
	t.Parallel()
	st, _ := newSelfTester(t, false)
	c, err := st.Check(context.Background(), worktree)
	require.NoError(t, err)
	require.False(t, c.ResumeOK)
	require.False(t, st.StillValidFor("2.1.345"))
}

func TestSelfTester_should_UseScratchPathOfSameLengthClass_When_RealPathIsLong(t *testing.T) {
	t.Parallel()
	st, cli := newSelfTester(t, true)
	real := "/" + strings.Repeat("d", 139)
	require.Len(t, real, 140)
	_, err := st.Check(context.Background(), real)
	require.NoError(t, err)
	cwd := cli.lastCWD.Load().(string)
	require.True(t, SameLengthClass(len(cwd), len(real)), "scratch %d vs real %d", len(cwd), len(real))
	require.NoDirExists(t, st.ScratchBase, "scratch removed")
	require.NoDirExists(t, st.Layout.ProjectDir(cwd), "fixture transcript removed")
}

func TestSelfTester_should_NotTrustCache_When_VersionChangedBeforeActivate(t *testing.T) {
	t.Parallel()
	st, cli := newSelfTester(t, true)
	_, err := st.Check(context.Background(), worktree)
	require.NoError(t, err)
	require.True(t, st.StillValidFor("2.1.345"))
	require.False(t, st.StillValidFor("2.2.0"), "R24: upgrade between self-test and activate")
	_ = cli
}

type slowSummary struct{ d time.Duration }

func (s slowSummary) Summarize(ctx context.Context) (string, error) {
	select {
	case <-time.After(s.d):
		return "summary", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

type stubbornSummary struct{ release chan struct{} }

func (s stubbornSummary) Summarize(context.Context) (string, error) {
	<-s.release
	return "late", nil
}

func TestGenerateSummary_should_ContinueWithoutSummary_When_GeneratorExceedsDeadline(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		res := GenerateSummary(context.Background(), slowSummary{d: 120 * time.Second}, true, SummaryDeadline)
		require.False(t, res.Ready)
		require.Empty(t, res.Text)
	})
}

func TestGenerateSummary_should_ReturnText_When_GeneratorFinishesInTime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		res := GenerateSummary(context.Background(), slowSummary{d: 5 * time.Second}, true, SummaryDeadline)
		require.Equal(t, SummaryResult{Text: "summary", Ready: true}, res)
	})
}

func TestGenerateSummary_should_SkipAndNotBlock_When_NoConversationOrGeneratorIgnoresContext(t *testing.T) {
	t.Parallel()
	require.Equal(t, SummaryResult{}, GenerateSummary(context.Background(), slowSummary{d: time.Hour}, false, SummaryDeadline))
	require.Equal(t, SummaryResult{}, GenerateSummary(context.Background(), nil, true, SummaryDeadline))
	synctest.Test(t, func(t *testing.T) {
		port := stubbornSummary{release: make(chan struct{})}
		res := GenerateSummary(context.Background(), port, true, SummaryDeadline)
		require.False(t, res.Ready)
		close(port.release)
	})
}

package mergehold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/github"
)

// fakeGitHub is one repository's open PRs (number -> armed method) and main health.
type fakeGitHub struct {
	open       map[int]string
	check      github.CheckResult
	healthErr  error
	disableErr error
	enableErr  error
	openErr    error
	onEnable   func()
	calls      []string
}

func (f *fakeGitHub) MainHealth(context.Context, github.RepoRef) (github.MainHealth, error) {
	return github.MainHealth{Branch: "main", Required: map[string]github.CheckResult{"bazel": f.check}}, f.healthErr
}

func (f *fakeGitHub) OpenPRs(context.Context, github.RepoRef) ([]github.OpenPR, error) {
	f.calls = append(f.calls, "list")
	prs := make([]github.OpenPR, 0, len(f.open))
	for n, m := range f.open {
		prs = append(prs, github.OpenPR{Number: n, AutoMergeMethod: m})
	}
	return prs, f.openErr
}

func (f *fakeGitHub) EnableAutoMerge(_ context.Context, _ github.RepoRef, n int, method string) error {
	f.calls = append(f.calls, fmt.Sprintf("enable %d %s", n, method))
	if f.onEnable != nil {
		f.onEnable()
	}
	if f.enableErr != nil {
		return f.enableErr
	}
	f.open[n] = method
	return nil
}

func (f *fakeGitHub) DisableAutoMerge(_ context.Context, _ github.RepoRef, n int) error {
	f.calls = append(f.calls, fmt.Sprintf("disable %d", n))
	if f.disableErr != nil {
		return f.disableErr
	}
	f.open[n] = ""
	return nil
}

type rig struct {
	on     bool
	gh     *fakeGitHub
	repo   github.RepoRef
	notes  []string
	bodies []string
	ports  Ports
	path   string
	holder *Hold
	// targets is what the next sweep sees.
	targets *Targets
}

func newRig(t *testing.T, open map[int]string, tracked ...int) *rig {
	t.Helper()
	repo, err := github.NewRepoRef("o", "r")
	require.NoError(t, err)
	r := &rig{gh: &fakeGitHub{open: open, check: github.CheckPassing}, repo: repo, path: filepath.Join(t.TempDir(), "hold.json")}
	targets := Targets{Repos: []github.RepoRef{repo}}
	for _, n := range tracked {
		targets.PRs = append(targets.PRs, TrackedPR{Repo: repo, Number: n, Active: true})
	}
	r.targets = &targets
	r.ports = Ports{
		Switch:    func() bool { return r.on },
		WatchMain: func() bool { return true },
		Targets:   func(context.Context) (Targets, error) { return *r.targets, nil },
		GitHub:    r.gh,
		Notify: func(title, body string, _ bool) {
			r.notes, r.bodies = append(r.notes, title), append(r.bodies, body)
		},
	}
	r.holder = New(r.path, r.ports)
	return r
}

func (r *rig) sweep() {
	r.gh.calls = nil
	r.holder.Sweep(context.Background())
}

func TestSweep_should_DisarmAndRearmTrackedPRs_When_SwitchFlips(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH", 2: "MERGE", 3: "", 9: "SQUASH"}, 1, 2, 3)

	r.on = true
	r.sweep()
	assert.Equal(t, map[int]string{1: "", 2: "", 3: "", 9: "SQUASH"}, r.gh.open, "only backlog PRs are disarmed")
	assert.True(t, r.holder.Held(r.repo))

	r.on = false
	r.holder = New(r.path, r.ports) // a restart keeps what was disarmed
	r.sweep()
	assert.Equal(t, map[int]string{1: "SQUASH", 2: "MERGE", 3: "", 9: "SQUASH"}, r.gh.open)
	r.sweep()
	assert.Empty(t, r.gh.calls)
}

func TestSweep_should_ArmDeferredPR_When_Released(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{4: ""}, 4)
	r.on = true
	r.holder.Defer(r.repo, 4)
	r.sweep()
	assert.Equal(t, "", r.gh.open[4])

	r.on = false
	r.sweep()
	assert.Equal(t, "SQUASH", r.gh.open[4])
}

func TestSweep_should_HoldAndNotifyOnce_When_MainIsRed_AndReleaseWhenGreen(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)

	r.gh.check = github.CheckFailing
	r.sweep()
	r.sweep()
	assert.True(t, r.holder.Held(r.repo))
	assert.Equal(t, "", r.gh.open[1])
	assert.Equal(t, []string{"Backlog auto-merge held: main is red"}, r.notes)
	assert.Equal(t, "Held by red main: o/r (bazel)", r.holder.Status())

	r.holder = New(r.path, r.ports)
	r.gh.check = github.CheckUnknown
	r.sweep()
	assert.True(t, r.holder.Held(r.repo), "an unfinished run does not release")
	r.gh.healthErr = errors.New("rate limited")
	r.gh.check = github.CheckPassing
	r.sweep()
	assert.True(t, r.holder.Held(r.repo), "a failed lookup does not release")

	r.gh.healthErr = nil
	r.sweep()
	assert.False(t, r.holder.Held(r.repo))
	assert.Equal(t, "SQUASH", r.gh.open[1])
	assert.Equal(t, "Backlog auto-merge released: main is green", r.notes[len(r.notes)-1])
	assert.Len(t, r.notes, 2)
}

func TestSweep_should_TouchNoPR_When_SwitchOffAndMainGreen(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH", 2: ""}, 1, 2)
	r.sweep()
	assert.Empty(t, r.gh.calls)
	assert.Empty(t, r.notes)
	assert.False(t, r.holder.Held(r.repo))
}

func TestSweep_should_ForgetClosedPR_And_NotifyOnce_When_DisarmFails(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.on = true
	r.gh.disableErr = errors.New("boom")
	r.sweep()
	r.sweep()
	assert.Equal(t, []string{"Backlog auto-merge hold failed"}, r.notes)

	delete(r.gh.open, 1) // merged or closed
	r.sweep()
	r.on = false
	r.sweep()
	assert.Empty(t, r.gh.calls)
}

func TestSweep_should_NotifyOnce_When_DisarmKeepsFailingOnInactiveItem(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.targets.PRs[0].Active = false
	r.on = true
	r.gh.disableErr = errors.New("boom")
	for range 4 {
		r.sweep()
	}
	assert.Equal(t, []string{"Backlog auto-merge hold failed"}, r.notes)
}

func TestSweep_should_NotRearm_When_ItemIsNoLongerActive(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.on = true
	r.sweep()

	r.on = false
	r.targets.PRs[0].Active = false
	r.sweep()
	assert.Equal(t, "", r.gh.open[1])
	r.sweep()
	assert.Empty(t, r.gh.calls)
}

func TestSweep_should_GiveUpRearming_When_ItKeepsFailing(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.on = true
	r.sweep()

	r.on = false
	r.gh.enableErr = errors.New("auto-merge is not allowed")
	for range maxReleaseAttempts {
		r.sweep()
	}
	assert.Equal(t, []string{"Backlog auto-merge hold failed"}, r.notes)
	r.sweep()
	assert.Empty(t, r.gh.calls)
}

func TestHeld_should_MatchAcrossGitHubHostSpellings(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{})
	explicit, err := github.NewRepoRefWithHost("o", "r", "github.com")
	require.NoError(t, err)
	r.targets.Repos = []github.RepoRef{explicit, r.repo}
	r.gh.check = github.CheckFailing
	r.sweep()

	assert.True(t, r.holder.Held(r.repo))
	assert.True(t, r.holder.Held(explicit))
	assert.Len(t, r.notes, 1)
}

func TestRun_should_SweepAgainAtOnce_When_SwitchChanges(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{})
	var on atomic.Bool
	sweeps := make(chan bool, 16)
	r.ports.Switch = on.Load
	r.ports.Targets = func(context.Context) (Targets, error) {
		sweeps <- on.Load()
		return Targets{}, nil
	}
	h := New(r.path, r.ports)
	h.pollEvery, h.sweepEvery = time.Millisecond, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	next := func() bool {
		select {
		case v := <-sweeps:
			return v
		case <-time.After(5 * time.Second):
			t.Fatal("no sweep")
			return false
		}
	}
	assert.False(t, next(), "first sweep")
	on.Store(true)
	assert.True(t, next(), "a flip does not wait for the next interval")
}

func TestSweep_should_KeepPR_When_DeferredWhileTargetsAreListed(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{4: ""}, 4)
	r.targets.PRs[0].Active = false // the listing predates the item reopening
	r.on = true
	r.ports.Targets = func(context.Context) (Targets, error) {
		r.holder.Defer(r.repo, 4)
		return *r.targets, nil
	}
	r.holder = New(r.path, r.ports)
	r.sweep()

	r.on = false
	r.targets.PRs[0].Active = true
	r.ports.Targets = func(context.Context) (Targets, error) { return *r.targets, nil }
	r.holder = New(r.path, r.ports)
	r.sweep()
	assert.Equal(t, "SQUASH", r.gh.open[4])
}

func TestSweep_should_NeitherForgetNorArm_When_DeferredPRIsMissingFromTargets(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{4: ""}, 4)
	r.holder.Defer(r.repo, 4)
	listed := r.targets.PRs
	r.targets.PRs = nil
	r.sweep()
	assert.Equal(t, "", r.gh.open[4])

	r.targets.PRs = listed
	r.sweep()
	assert.Equal(t, "SQUASH", r.gh.open[4])
}

func TestSweep_should_StopRearming_When_SwitchComesOnMidSweep(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "", 2: ""}, 1, 2)
	r.holder.Defer(r.repo, 1)
	r.holder.Defer(r.repo, 2)
	r.gh.onEnable = func() { r.on = true }
	r.sweep()
	assert.Len(t, r.gh.calls, 2, "list and one enable")

	r.gh.onEnable = nil
	r.sweep()
	r.on = false
	r.sweep()
	assert.Equal(t, map[int]string{1: "SQUASH", 2: "SQUASH"}, r.gh.open)
}

func TestDisarm_should_DisableNow_And_RearmOnRelease(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.holder.Disarm(context.Background(), r.repo, 1)
	assert.Equal(t, "", r.gh.open[1])
	r.sweep()
	assert.Equal(t, "SQUASH", r.gh.open[1])
}

func TestSweep_should_SetUnreadableStateAside_And_TellTheOwner(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: ""}, 1)
	require.NoError(t, os.WriteFile(r.path, []byte("{broken"), 0o600))
	r.holder = New(r.path, r.ports)
	r.sweep()
	r.holder.Defer(r.repo, 1)
	r.sweep()

	kept, err := os.ReadFile(r.path + ".corrupt")
	require.NoError(t, err)
	assert.Equal(t, "{broken", string(kept))
	assert.Equal(t, []string{"Backlog auto-merge hold state was lost"}, r.notes)
}

func TestSweep_should_NotifyOnce_When_MainCheckKeepsFailing(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{})
	r.gh.healthErr = errors.New("forbidden")
	for range healthFailureLimit - 1 {
		r.sweep()
	}
	assert.Empty(t, r.notes)
	for range healthFailureLimit {
		r.sweep()
	}
	assert.Equal(t, []string{"Backlog cannot check main"}, r.notes)

	r.gh.healthErr = nil
	r.sweep()
	r.gh.healthErr = errors.New("forbidden")
	for range healthFailureLimit {
		r.sweep()
	}
	assert.Len(t, r.notes, 2, "a success restarts the count")
}

func TestSweep_should_StillSayMergeManually_When_DisarmFailedEarlier(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: "SQUASH"}, 1)
	r.on = true
	r.gh.disableErr = errors.New("timeout")
	r.sweep()

	r.gh.open[1] = "" // the disable had applied after all
	r.on = false
	r.gh.enableErr = errors.New("not allowed")
	r.sweep()
	require.Len(t, r.bodies, 2)
	assert.Contains(t, r.bodies[1], "merge it manually")
}

func TestSweep_should_StateTheLimits_When_MainTurnsRed(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{})
	r.gh.check = github.CheckFailing
	r.sweep()
	require.Len(t, r.bodies, 1)
	assert.Contains(t, r.bodies[0], "owner switch off does not clear")
	assert.Contains(t, r.bodies[0], "`gh pr merge` is not blocked")
}

func TestSweep_should_TryRearmingExactlyTheLimit(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: ""}, 1)
	r.holder.Defer(r.repo, 1)
	r.gh.enableErr = errors.New("not allowed")
	enables := 0
	r.gh.onEnable = func() { enables++ }
	for range maxReleaseAttempts + 3 {
		r.sweep()
	}
	assert.Equal(t, maxReleaseAttempts, enables)
}

func TestSweep_should_KeepDeferredPR_When_ListingOpenPRsFails(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{1: ""}, 1)
	r.holder.Defer(r.repo, 1)
	r.gh.openErr = errors.New("rate limited")
	r.sweep()
	assert.Equal(t, []string{"list"}, r.gh.calls)

	r.gh.openErr = nil
	r.sweep()
	assert.Equal(t, "SQUASH", r.gh.open[1])
}

func TestSweep_should_ReleaseRedRepo_When_NoTargetsRemainAfterRestart(t *testing.T) {
	t.Parallel()
	r := newRig(t, map[int]string{})
	r.gh.check = github.CheckFailing
	r.sweep()

	r.targets = &Targets{}
	r.gh.check = github.CheckPassing
	r.holder = New(r.path, r.ports)
	assert.True(t, r.holder.Held(r.repo))
	r.sweep()
	assert.False(t, r.holder.Held(r.repo))
}

func TestNextFailing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		before   []string
		required map[string]github.CheckResult
		want     []string
	}{
		"failing holds":                {nil, map[string]github.CheckResult{"a": github.CheckFailing}, []string{"a"}},
		"unknown alone does not hold":  {nil, map[string]github.CheckResult{"a": github.CheckUnknown}, nil},
		"unknown keeps a held check":   {[]string{"a"}, map[string]github.CheckResult{"a": github.CheckUnknown}, []string{"a"}},
		"passing releases":             {[]string{"a"}, map[string]github.CheckResult{"a": github.CheckPassing}, nil},
		"absent releases":              {[]string{"a"}, map[string]github.CheckResult{}, nil},
		"sorted, others not inherited": {[]string{"b"}, map[string]github.CheckResult{"c": github.CheckFailing, "b": github.CheckUnknown, "a": github.CheckUnknown}, []string{"b", "c"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, nextFailing(tc.before, tc.required))
		})
	}
}

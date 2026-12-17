package remote

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
)

type fakeProber struct {
	name    string
	started bool
	stopped bool
}

func (f *fakeProber) Start(context.Context) { f.started = true }
func (f *fakeProber) Stop()                 { f.stopped = true }

type proberSetFixture struct {
	set     *ProberSet
	mu      sync.Mutex
	remotes []config.RemoteConfig
	built   []*fakeProber
	failFor map[string]bool
}

func newProberSetFixture() *proberSetFixture {
	f := &proberSetFixture{failFor: map[string]bool{}}
	f.set = &ProberSet{
		ctx:     context.Background(),
		running: map[string]runningProber{},
		list: func() []config.RemoteConfig {
			f.mu.Lock()
			defer f.mu.Unlock()
			return append([]config.RemoteConfig(nil), f.remotes...)
		},
		build: func(rc *config.RemoteConfig) (proberHandle, error) {
			if f.failFor[rc.Name] {
				return nil, errors.New("flag off")
			}
			p := &fakeProber{name: rc.Name}
			f.built = append(f.built, p)
			return p, nil
		},
	}
	return f
}

func (f *proberSetFixture) setRemotes(rcs ...config.RemoteConfig) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remotes = rcs
}

func TestProberSet_should_StartProberForCreatedRemote_When_SyncSeesNewRemote(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.setRemotes(config.RemoteConfig{Name: "a"})
	f.set.Sync()
	f.setRemotes(config.RemoteConfig{Name: "a"}, config.RemoteConfig{Name: "b"})

	f.set.Sync()

	require.Len(t, f.built, 2, "a is not rebuilt when unchanged")
	assert.True(t, f.built[1].started)
	assert.False(t, f.built[0].stopped)
}

func TestProberSet_should_StopProber_When_RemoteDeleted(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.setRemotes(config.RemoteConfig{Name: "a"})
	f.set.Sync()
	f.setRemotes()

	f.set.Sync()

	assert.True(t, f.built[0].stopped)
}

func TestProberSet_should_RebuildProber_When_RemoteEdited(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.setRemotes(config.RemoteConfig{Name: "a", Target: "x"})
	f.set.Sync()
	f.setRemotes(config.RemoteConfig{Name: "a", Target: "y"})

	f.set.Sync()

	require.Len(t, f.built, 2)
	assert.True(t, f.built[0].stopped)
	assert.True(t, f.built[1].started)
}

func TestProberSet_should_RetryBuild_When_PreviousBuildFailed(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.failFor["a"] = true
	f.setRemotes(config.RemoteConfig{Name: "a"})
	f.set.Sync()
	require.Empty(t, f.built)
	f.failFor["a"] = false

	f.set.Sync()

	require.Len(t, f.built, 1)
}

func TestProberSet_should_StopEverythingAndIgnoreSync_When_Stopped(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.setRemotes(config.RemoteConfig{Name: "a"})
	f.set.Sync()

	f.set.Stop()
	f.set.Sync()

	assert.True(t, f.built[0].stopped)
	assert.Len(t, f.built, 1)
}

func TestProberSet_should_NotBlockStop_When_SyncIsBuildingAProber(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	entered, release := make(chan struct{}), make(chan struct{})
	built := &fakeProber{name: "a"}
	f.set.build = func(*config.RemoteConfig) (proberHandle, error) {
		close(entered)
		<-release
		return built, nil
	}
	f.setRemotes(config.RemoteConfig{Name: "a"})
	syncDone := make(chan struct{})
	go func() { f.set.Sync(); close(syncDone) }()
	<-entered

	stopDone := make(chan struct{})
	go func() { f.set.Stop(); close(stopDone) }()
	select {
	case <-stopDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop blocked behind a Sync that is still building a prober")
	}
	close(release)
	<-syncDone

	assert.False(t, built.started, "a prober built after Stop must not start")
	assert.True(t, built.stopped, "a prober built after Stop must be released")
}

func TestProberSet_should_LogBuildFailureOncePerRemote_When_SyncRepeats(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.failFor["a"] = true
	var logged []string
	f.set.logBuildErr = func(name string, _ error) { logged = append(logged, name) }
	f.setRemotes(config.RemoteConfig{Name: "a"})

	f.set.Sync()
	f.set.Sync()
	f.set.Sync()

	assert.Equal(t, []string{"a"}, logged)
}

func TestProberSet_should_LogBuildFailureAgain_When_RemoteIsEditedAfterFailing(t *testing.T) {
	t.Parallel()
	f := newProberSetFixture()
	f.failFor["a"] = true
	var logged []string
	f.set.logBuildErr = func(name string, _ error) { logged = append(logged, name) }
	f.setRemotes(config.RemoteConfig{Name: "a", Host: "h1"})
	f.set.Sync()

	f.setRemotes(config.RemoteConfig{Name: "a", Host: "h2"})
	f.set.Sync()

	assert.Equal(t, []string{"a", "a"}, logged, "a new config that still fails to build is a new failure")
}

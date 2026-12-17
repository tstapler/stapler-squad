package remote

import (
	"context"
	"reflect"
	"sync"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// proberHandle is the part of a health prober the set drives.
type proberHandle interface {
	Start(ctx context.Context)
	Stop()
}

type runningProber struct {
	remote config.RemoteConfig
	handle proberHandle
}

// ProberSet keeps one health prober per saved remote in step with the config: Sync starts a prober
// for a new remote, stops the one for a deleted remote, and rebuilds the one for an edited remote
// (its liveness view belongs to a transport the edit evicted).
type ProberSet struct {
	syncMu      sync.Mutex // serializes Sync; never taken by Stop, so Stop never waits on build I/O
	mu          sync.Mutex // guards running and stopped; held only for map work, never across build or Stop
	ctx         context.Context
	list        func() []config.RemoteConfig
	build       func(*config.RemoteConfig) (proberHandle, error)
	running     map[string]runningProber
	stopped     bool
	failed      map[string]config.RemoteConfig // the config whose build failure was already logged, per remote; guarded by syncMu
	logBuildErr func(name string, err error)
}

// NewProberSet builds a set whose probers run until ctx ends or Stop is called.
func NewProberSet(ctx context.Context, reg *remoteregistry.Registry, load func() *config.Config, publisher sshremote.HealthEventPublisher, trust HostTrustChecker) *ProberSet {
	lookup := remoteregistry.LookupFromConfig(load)
	return &ProberSet{
		ctx:     ctx,
		list:    func() []config.RemoteConfig { return load().Remotes },
		running: map[string]runningProber{},
		build: func(rc *config.RemoteConfig) (proberHandle, error) {
			return BuildRemoteHealthProber(reg, rc, publisher, trust, WithRemoteLookup(lookup))
		},
	}
}

// Sync reconciles the running probers with the saved remotes. A remote whose prober cannot be built
// (for example its kind's flag is off) is retried on the next Sync but logged only once.
// Building (keychain and known-hosts reads) and stopping (waits for an in-flight probe) run outside p.mu.
func (p *ProberSet) Sync() {
	p.syncMu.Lock()
	defer p.syncMu.Unlock()
	wanted := map[string]config.RemoteConfig{}
	for _, rc := range p.list() {
		wanted[rc.Name] = rc
	}
	toStop, toBuild, ok := p.plan(wanted)
	if !ok {
		return
	}
	for _, h := range toStop {
		h.Stop()
	}
	for name := range p.failed {
		if _, still := wanted[name]; !still {
			delete(p.failed, name)
		}
	}
	for _, rc := range toBuild {
		handle, err := p.build(&rc)
		if err != nil {
			p.reportBuildErr(rc, err)
			continue
		}
		delete(p.failed, rc.Name)
		if !p.adopt(rc, handle) {
			handle.Stop()
			return
		}
		log.Info("RemoteHealthProber started", "remote", rc.Name)
	}
}

// plan removes the probers to stop from the running set and lists the remotes to build; ok is
// false once the set is stopped.
func (p *ProberSet) plan(wanted map[string]config.RemoteConfig) (toStop []proberHandle, toBuild []config.RemoteConfig, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil, nil, false
	}
	for name, cur := range p.running {
		// DeepEqual must see every RemoteConfig field: a field it ignored would let an edit keep a stale prober.
		if want, found := wanted[name]; !found || !reflect.DeepEqual(want, cur.remote) {
			toStop = append(toStop, cur.handle)
			delete(p.running, name)
		}
	}
	for name, rc := range wanted {
		if _, running := p.running[name]; !running {
			toBuild = append(toBuild, rc)
		}
	}
	return toStop, toBuild, true
}

// adopt starts handle and records it, unless Stop ran meanwhile (then it reports false and the caller releases it).
func (p *ProberSet) adopt(rc config.RemoteConfig, handle proberHandle) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	handle.Start(p.ctx) // only spawns goroutines
	p.running[rc.Name] = runningProber{remote: rc, handle: handle}
	return true
}

func (p *ProberSet) reportBuildErr(rc config.RemoteConfig, err error) {
	name := rc.Name
	if logged, seen := p.failed[name]; seen && reflect.DeepEqual(logged, rc) {
		return
	}
	if p.failed == nil {
		p.failed = map[string]config.RemoteConfig{}
	}
	p.failed[name] = rc
	if p.logBuildErr != nil {
		p.logBuildErr(name, err)
		return
	}
	log.Error("failed to build RemoteHealthProber, connection indicator will not update live for this remote", "remote", name, "err", err)
}

// Stop stops every running prober; later Sync calls do nothing.
func (p *ProberSet) Stop() {
	p.mu.Lock()
	p.stopped = true
	handles := make([]proberHandle, 0, len(p.running))
	for name, cur := range p.running {
		handles = append(handles, cur.handle)
		delete(p.running, name)
	}
	p.mu.Unlock()
	for _, h := range handles {
		h.Stop()
	}
}

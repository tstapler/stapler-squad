package remoteregistry

import (
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// WarnCommandRemotes logs one WARN per saved command-bearing remote at startup, naming the remote and
// the binary it would run, so an operator sees what executes on their behalf. It never logs the
// argv's other elements, the target or any environment value.
func WarnCommandRemotes(cfg *config.Config) {
	warnCommandRemotes(cfg, cmdtransport.ResolveBinary)
}

func warnCommandRemotes(cfg *config.Config, resolve func(string) (string, error)) {
	warnCommandRemotesFor(cfg, resolve, nil)
}

// WarnCommandRemotesFor is WarnCommandRemotes limited to kinds reg has a factory for, so a remote
// whose kind cannot run is not announced as running this binary.
func WarnCommandRemotesFor(reg *Registry, cfg *config.Config) {
	registered := map[remotespec.RemoteKind]bool{}
	for _, k := range reg.Kinds() {
		registered[k] = true
	}
	warnCommandRemotesFor(cfg, cmdtransport.ResolveBinary, func(k remotespec.RemoteKind) bool { return registered[k] })
}

func warnCommandRemotesFor(cfg *config.Config, resolve func(string) (string, error), hasFactory func(remotespec.RemoteKind) bool) {
	for i := range cfg.Remotes {
		rc := &cfg.Remotes[i]
		caps, ok := remotespec.Capabilities(KindOf(rc))
		if !ok || !caps.CommandBearing || len(rc.Command) == 0 {
			continue
		}
		if hasFactory != nil && !hasFactory(KindOf(rc)) {
			continue
		}
		bin, err := resolve(rc.Command[0])
		if err != nil {
			log.Warn("command remote configured; its binary does not resolve", "remote", rc.Name, "kind", rc.Kind)
			continue
		}
		log.Warn("command remote configured; stapler-squad runs this binary as you on every connection", "remote", rc.Name, "kind", rc.Kind, "binary", bin)
	}
}

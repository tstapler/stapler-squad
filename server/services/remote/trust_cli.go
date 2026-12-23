package remote

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Refusals TrustSavedRemote returns before it spawns anything.
var (
	ErrTrustUnknownRemote = errors.New("no remote configured with that name")
	ErrTrustNotRequired   = errors.New("this remote's kind does not use a pinned host key")
	// ErrTrustDeclined: the operator answered no, or gave no answer. Nothing was written.
	ErrTrustDeclined = errors.New("host key not trusted: confirmation declined")
	// ErrTrustFingerprintMismatch: the presented key differs from the pinned fingerprint. Nothing was written.
	ErrTrustFingerprintMismatch = errors.New("presented host key does not match the pinned fingerprint")
)

// HostKeyTruster is the known-hosts store as the trust flow uses it. *sshremote.KnownHostsStore satisfies it.
type HostKeyTruster interface {
	IsHostTrusted(host string) (bool, error)
	TrustBound(host string, key ssh.PublicKey, binding string) error
}

// PresentedKey is what the operator is asked to confirm. It carries the SHA256 fingerprint only,
// never key material.
type PresentedKey struct {
	Remote      string
	Identity    string
	Fingerprint string
	// Replacing is true when a key is already trusted for Identity and confirming overwrites it.
	Replacing bool
}

// TransportProbe runs the post-trust connection probe over the remote's transport. It is a port so
// this package does not import the probe implementation; the caller wires it.
type TransportProbe func(ctx context.Context, tr remoteregistry.Transport, rc *config.RemoteConfig) (remotespec.ProbeReport, error)

// SharedStepsProbe adapts a runner-agnostic probe function (cmdtransport.RunSharedSteps) to a
// TransportProbe over the transport's Runner.
func SharedStepsProbe(run func(ctx context.Context, r tmux.CommandRunner, basePath string) (remotespec.ProbeReport, error)) TransportProbe {
	return func(ctx context.Context, tr remoteregistry.Transport, rc *config.RemoteConfig) (remotespec.ProbeReport, error) {
		return run(ctx, tr.Runner(), rc.BasePath)
	}
}

// PreferTransportProbe runs the transport's own probe (remoteregistry.Prober) when its kind has one,
// so the trust command prints the full ordered report; otherwise it uses fallback.
func PreferTransportProbe(fallback TransportProbe) TransportProbe {
	return func(ctx context.Context, tr remoteregistry.Transport, rc *config.RemoteConfig) (remotespec.ProbeReport, error) {
		if p, ok := tr.(remoteregistry.Prober); ok {
			report, err := p.Probe(ctx, rc.BasePath)
			if !errors.Is(err, remoteregistry.ErrNoProber) {
				return report, err
			}
		}
		return fallback(ctx, tr, rc)
	}
}

// TrustDeps are the collaborators of TrustSavedRemote.
type TrustDeps struct {
	Registry   *remoteregistry.Registry
	Lookup     func(name string) (config.RemoteConfig, bool)
	KnownHosts HostKeyTruster
	// Confirm is asked once, only when no fingerprint is pinned. Returning false or an error writes nothing.
	Confirm func(PresentedKey) (bool, error)
	// Probe, when set, runs after a successful trust.
	Probe TransportProbe
}

// TrustOptions selects the remote and, optionally, pins the expected fingerprint.
type TrustOptions struct {
	Name string
	// Fingerprint is "SHA256:<value>"; when set the key is trusted without Confirm if it matches.
	Fingerprint string
	// OnPresented, when set, runs once the key is presented and before the decision, so a caller can
	// print what the operator is deciding on.
	OnPresented func(PresentedKey)
}

// TrustResult describes a completed trust.
type TrustResult struct {
	PresentedKey
	// Report is the post-trust probe result; nil when no Probe is configured.
	Report *remotespec.ProbeReport
}

// TrustSavedRemote is the one trust-on-first-use path for a saved remote whose kind requires a
// pinned host key. The operator's terminal is the trusted channel, so it bypasses the RPC caller
// fence, but it refuses what the fence would: the feature flag off, an unknown name, or a kind
// whose capability row does not require host-key trust. Every refusal happens before the wrapper
// is spawned. It decides on the capability row, never on a kind name.
//
// A key already trusted for the identity is replaced only after Confirm says yes or the pinned
// fingerprint matches. When Probe is set, a failed step does not undo the trust: the caller reads
// Report.Failed() to choose its exit status.
func TrustSavedRemote(ctx context.Context, deps TrustDeps, opts TrustOptions) (TrustResult, error) {
	rc, ok := deps.Lookup(opts.Name)
	if !ok {
		return TrustResult{}, fmt.Errorf("%w: %q", ErrTrustUnknownRemote, opts.Name)
	}
	kind := remoteregistry.KindOf(&rc)
	caps, err := deps.Registry.CheckEnabled(kind)
	if err != nil {
		return TrustResult{}, err
	}
	if !caps.RequiresHostKeyTrust {
		return TrustResult{}, fmt.Errorf("%w: kind %q", ErrTrustNotRequired, kind)
	}
	tr, err := deps.Registry.TransportFor(&rc)
	if err != nil {
		return TrustResult{}, err
	}
	presenter, ok := tr.(remoteregistry.HostKeyPresenter)
	if !ok {
		return TrustResult{}, remoteregistry.ErrNoHostKeyPresenter
	}

	key, err := presenter.PresentHostKey(ctx)
	if err != nil {
		return TrustResult{}, fmt.Errorf("start %q to read its host key: %w", opts.Name, err)
	}
	identity, binding := remotespec.HostKeyIdentity(kind, rc.Name), remotespec.IdentityBinding(kind, rc.Target, rc.Command)
	if tt, ok := tr.(remoteregistry.HostKeyTargeter); ok {
		target, terr := tt.HostKeyTarget(ctx)
		switch {
		case terr == nil:
			identity, binding = target.Identity, target.Binding
		case !errors.Is(terr, remoteregistry.ErrNoHostKeyTarget):
			return TrustResult{}, fmt.Errorf("resolve where %q's host key is pinned: %w", opts.Name, terr)
		}
	}
	replacing, err := deps.KnownHosts.IsHostTrusted(identity)
	if err != nil {
		return TrustResult{}, fmt.Errorf("read known hosts: %w", err)
	}
	presented := PresentedKey{Remote: rc.Name, Identity: identity, Fingerprint: sshremote.HostKeyFingerprint(key), Replacing: replacing}
	if opts.OnPresented != nil {
		opts.OnPresented(presented)
	}
	if err := decide(deps, opts, presented); err != nil {
		return TrustResult{PresentedKey: presented}, err
	}
	if err := deps.KnownHosts.TrustBound(identity, key, binding); err != nil {
		return TrustResult{PresentedKey: presented}, fmt.Errorf("write known hosts: %w", err)
	}

	res := TrustResult{PresentedKey: presented}
	if deps.Probe != nil {
		report, probeErr := deps.Probe(ctx, tr, &rc)
		res.Report = &report
		if probeErr != nil {
			return res, fmt.Errorf("probe after trust: %w", probeErr)
		}
	}
	return res, nil
}

// decide applies the pin when given, else asks the operator. A missing Confirm declines.
func decide(deps TrustDeps, opts TrustOptions, p PresentedKey) error {
	if opts.Fingerprint != "" {
		if opts.Fingerprint != p.Fingerprint {
			return fmt.Errorf("%w: pinned %s, presented %s", ErrTrustFingerprintMismatch, opts.Fingerprint, p.Fingerprint)
		}
		return nil
	}
	if deps.Confirm == nil {
		return ErrTrustDeclined
	}
	yes, err := deps.Confirm(p)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTrustDeclined, err)
	}
	if !yes {
		return ErrTrustDeclined
	}
	return nil
}

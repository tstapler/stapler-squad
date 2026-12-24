package remote

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
)

// probeViaRegistry tests a saved remote through its kind's transport. A kind with no registered
// factory or no probe is reported as unavailable, never as a direct dial of an empty host.
func (s *RemoteService) probeViaRegistry(ctx context.Context, rc *config.RemoteConfig) (*sessionv1.TestRemoteConnectionResponse, error) {
	tr, err := s.registry.TransportFor(rc)
	if err != nil {
		return nil, mapTransportError(rc, err)
	}
	prober, ok := tr.(remoteregistry.Prober)
	if !ok {
		return nil, unavailableKind(rc)
	}
	report, err := prober.Probe(ctx, rc.BasePath)
	if err != nil {
		if errors.Is(err, remoteregistry.ErrNoProber) {
			return nil, unavailableKind(rc)
		}
		return nil, connect.NewError(codeForContext(err), fmt.Errorf("probe %q: %w", rc.Name, err))
	}
	return reportToResponse(report), nil
}

func unavailableKind(rc *config.RemoteConfig) error {
	return connect.NewError(connect.CodeUnimplemented,
		fmt.Errorf("testing remotes of kind %q is not available in this build", remoteregistry.KindOf(rc)))
}

// mapTransportError turns a registry lookup failure into a Connect error. An unregistered kind is
// "not available"; an edit that raced the build is retryable (Aborted); anything else is a build
// failure of the transport.
func mapTransportError(rc *config.RemoteConfig, err error) error {
	if errors.Is(err, remoteregistry.ErrUnknownKind) {
		return unavailableKind(rc)
	}
	if errors.Is(err, remoteregistry.ErrEvictedDuringBuild) {
		return connect.NewError(connect.CodeAborted, fmt.Errorf("remote %q: %w", rc.Name, err))
	}
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("remote %q: %w", rc.Name, err))
}

func codeForContext(err error) connect.Code {
	switch {
	case errors.Is(err, context.Canceled):
		return connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return connect.CodeDeadlineExceeded
	default:
		return connect.CodeInternal
	}
}

// reportToResponse maps a probe report onto the existing response shape: success only when no step
// failed, the unknown-host-key branch with its fingerprint so the caller can offer to trust it, and
// otherwise the first failed step's cause.
func reportToResponse(r remotespec.ProbeReport) *sessionv1.TestRemoteConnectionResponse {
	report := reportToProto(r)
	if !r.Failed() {
		return &sessionv1.TestRemoteConnectionResponse{Success: true, Report: report}
	}
	if r.HostKeyFingerprint != "" {
		return &sessionv1.TestRemoteConnectionResponse{HostKeyUnknown: true, Fingerprint: r.HostKeyFingerprint, Report: report}
	}
	var failed []string
	for _, st := range r.Steps {
		if st.Outcome == remotespec.OutcomeFail {
			failed = append(failed, fmt.Sprintf("%s: %s", st.ID, st.Cause))
		}
	}
	// The wrapper's stderr tail may carry secrets, so it travels only in the structured report.
	return &sessionv1.TestRemoteConnectionResponse{ErrorMessage: strings.Join(failed, "; "), Report: report}
}

func reportToProto(r remotespec.ProbeReport) *sessionv1.ProbeReportProto {
	steps := make([]*sessionv1.ProbeStepProto, 0, len(r.Steps))
	for _, st := range r.Steps {
		steps = append(steps, &sessionv1.ProbeStepProto{Id: string(st.ID), Outcome: string(st.Outcome), Cause: st.Cause})
	}
	return &sessionv1.ProbeReportProto{Steps: steps, ResolvedPath: r.ResolvedPath, ArgvPreview: r.ArgvPreview, StderrTail: r.StderrTail}
}

// trustSavedCommandRemote commits a TOFU decision for a saved remote whose kind pins a host key. It
// re-reads the key the wrapper presents and requires its fingerprint to equal the one the caller was
// shown, exactly as the direct-ssh path does, then writes the entry for the remote's stdio identity.
func (s *RemoteService) trustSavedCommandRemote(ctx context.Context, rc *config.RemoteConfig, kind remotespec.RemoteKind, fingerprint string) (*connect.Response[sessionv1.TrustRemoteHostKeyResponse], error) {
	caps, err := s.gate(ctx, kind)
	if err != nil {
		return nil, err
	}
	if !caps.RequiresHostKeyTrust {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("trusting a host key for kind %q is not available in this build", kind))
	}
	// Trust spawns the wrapper to read its key, so it is rate limited like Test connection (ADR-002
	// item 8), in its own bucket: the UI trusts right after a test shows the fingerprint.
	if !s.cooldown.allow(trustCooldownKey(rc.Name)) {
		remoteregistry.RecordProbeCooldownRefusal(kind, rc.Name)
		return nil, connect.NewError(connect.CodeResourceExhausted,
			fmt.Errorf("a host key for remote %q was requested a moment ago; wait a few seconds before trusting again", rc.Name))
	}
	tr, err := s.registry.TransportFor(rc)
	if err != nil {
		return nil, mapTransportError(rc, err)
	}
	presenter, ok := tr.(remoteregistry.HostKeyPresenter)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("trusting a host key for kind %q is not available in this build", kind))
	}
	key, err := presenter.PresentHostKey(ctx)
	if err != nil {
		return connect.NewResponse(&sessionv1.TrustRemoteHostKeyResponse{
			ErrorMessage: fmt.Sprintf("could not reach %q to verify its host key: %v", rc.Name, err),
		}), nil
	}
	if actual := sshremote.HostKeyFingerprint(key); actual != fingerprint {
		return connect.NewResponse(&sessionv1.TrustRemoteHostKeyResponse{
			ErrorMessage: fmt.Sprintf("fingerprint mismatch: %q is currently presenting %s, not the %s you were shown -- refusing to trust; the key may have changed", rc.Name, actual, fingerprint),
		}), nil
	}
	identity, binding := remotespec.HostKeyIdentity(kind, rc.Name), remotespec.IdentityBinding(kind, rc.Target, rc.Command)
	if tt, ok := tr.(remoteregistry.HostKeyTargeter); ok {
		target, terr := tt.HostKeyTarget(ctx)
		switch {
		case terr == nil:
			identity, binding = target.Identity, target.Binding
		case !errors.Is(terr, remoteregistry.ErrNoHostKeyTarget):
			return connect.NewResponse(&sessionv1.TrustRemoteHostKeyResponse{
				ErrorMessage: fmt.Sprintf("could not resolve where %q's host key is pinned: %v", rc.Name, terr),
			}), nil
		}
	}
	if err := s.knownHosts.TrustBound(identity, key, binding); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to record host key: %w", err))
	}
	// The form confirms a trust with an immediate test; that test checks state trust just changed,
	// so the pre-trust test must not hold it in cooldown. Trust's own bucket still bounds spawns.
	s.cooldown.reset(rc.Name)
	return connect.NewResponse(&sessionv1.TrustRemoteHostKeyResponse{Success: true}), nil
}

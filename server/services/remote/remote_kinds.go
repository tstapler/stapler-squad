package remote

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

// SavedProbe tests a saved, command-bearing remote. The default probes through the registry's
// transport for the remote's kind (probeViaRegistry); WithSavedProbe replaces it.
type SavedProbe func(ctx context.Context, rc *config.RemoteConfig) (*sessionv1.TestRemoteConnectionResponse, error)

// WithSavedProbe sets how TestRemoteConnection probes a saved command-bearing remote.
func WithSavedProbe(p SavedProbe) ServiceOption {
	return func(s *RemoteService) { s.savedProbe = p }
}

// WithProbeCooldown overrides the per-remote probe cooldown and its clock.
func WithProbeCooldown(window time.Duration, now func() time.Time) ServiceOption {
	return func(s *RemoteService) { s.cooldown = newProbeCooldown(window, now) }
}

// gate admits a request that involves kinds (the saved remote's kind first, then the requested one).
// Order matters: the caller fence runs first whenever any kind is command-bearing, so an
// unauthenticated caller learns nothing about flags or capabilities; then the last kind's feature
// flag is checked. It returns the capability row of the last kind.
func (s *RemoteService) gate(ctx context.Context, kinds ...remotespec.RemoteKind) (remotespec.KindCapabilities, error) {
	for _, k := range kinds {
		if caps, ok := remotespec.Capabilities(k); ok && caps.CommandBearing {
			if err := requireAuthenticatedCaller(ctx); err != nil {
				return remotespec.KindCapabilities{}, err
			}
			break
		}
	}
	caps, err := s.registry.CheckEnabled(kinds[len(kinds)-1])
	return caps, kindError(err)
}

// kindError maps registry kind errors to Connect codes; nil stays nil.
func kindError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, remoteregistry.ErrKindDisabled):
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%w (feature flags are set in config.json, not through the API)", err))
	case errors.Is(err, remoteregistry.ErrUnknownKind):
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

// parseKind maps the wire kind to a RemoteKind; the empty kind is ssh.
func parseKind(wire string) (remotespec.RemoteKind, error) {
	kind, err := remotespec.ParseKind(wire)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err)
	}
	return kind, nil
}

// requireAcknowledgement enforces the UX contract that a command-bearing remote is saved only after
// the operator confirmed the trust wording. It is never an authorization input.
func requireAcknowledgement(caps remotespec.KindCapabilities, acknowledged bool) error {
	if caps.CommandBearing && !acknowledged {
		return connect.NewError(connect.CodeInvalidArgument,
			errors.New("acknowledge_trust must be true for a command-bearing remote: confirm that the command runs as you on every connection"))
	}
	return nil
}

// savedCommandBearing returns the saved remote name refers to when its kind is command-bearing or
// has no table row, so the caller takes the fenced path instead of dialing a host the remote lacks.
func (s *RemoteService) savedCommandBearing(name string) (*config.RemoteConfig, remotespec.RemoteKind, bool) {
	if name == "" {
		return nil, "", false
	}
	saved, ok := s.loadConfig().RemoteByName(name)
	if !ok {
		return nil, "", false
	}
	kind := remoteregistry.KindOf(saved)
	caps, known := remotespec.Capabilities(kind)
	return saved, kind, !known || caps.CommandBearing
}

// testSavedCommandRemote runs the fence, the flag check and the probe cooldown, then the kind's probe.
func (s *RemoteService) testSavedCommandRemote(ctx context.Context, rc *config.RemoteConfig, kind remotespec.RemoteKind) (*connect.Response[sessionv1.TestRemoteConnectionResponse], error) {
	if _, err := s.gate(ctx, kind); err != nil {
		return nil, err
	}
	if !s.cooldown.allow(rc.Name) {
		remoteregistry.RecordProbeCooldownRefusal(kind, rc.Name)
		return nil, connect.NewError(connect.CodeResourceExhausted,
			fmt.Errorf("remote %q was tested a moment ago; wait a few seconds before testing again", rc.Name))
	}
	resp, err := s.savedProbe(ctx, rc)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(resp), nil
}

// +api: remote:update
// UpdateRemote replaces the editable fields of a saved remote. The kind is immutable. The fence and the
// capability checks run before the kind comparison, so an unauthenticated caller gets Unauthenticated.
func (s *RemoteService) UpdateRemote(
	ctx context.Context,
	req *connect.Request[sessionv1.UpdateRemoteRequest],
) (*connect.Response[sessionv1.UpdateRemoteResponse], error) {
	msg := req.Msg
	if msg.Name == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
	}
	reqKind, err := parseKind(msg.Kind)
	if err != nil {
		return nil, err
	}
	cfg := s.loadConfig()
	saved, found := cfg.RemoteByName(msg.Name)
	kinds := []remotespec.RemoteKind{reqKind}
	if found {
		kinds = []remotespec.RemoteKind{remoteregistry.KindOf(saved), reqKind}
	}
	caps, err := s.gate(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no remote configured named %q", msg.Name))
	}
	if remoteregistry.KindOf(saved) != reqKind {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("kind cannot be changed; delete the remote and add it again"))
	}
	if err := requireAcknowledgement(caps, msg.AcknowledgeTrust); err != nil {
		return nil, err
	}
	candidate := *saved
	candidate.Host, candidate.User, candidate.BasePath = hostWithPortIfSet(msg.Host, msg.Port), msg.User, msg.BasePath
	candidate.Command, candidate.Target, candidate.Alias, candidate.EnvPassthrough = msg.Command, msg.Target, msg.Alias, msg.EnvPassthrough
	if err := s.validateCandidate(&candidate); err != nil {
		return nil, err
	}
	if candidate.Host != saved.Host {
		if err := s.requireTrustedHost(&candidate); err != nil {
			return nil, err
		}
	}
	// Compare against the saved remote as it would be pinned now, so a legacy bare argv[0] being
	// pinned by an unrelated edit does not look like a changed command and forget the host key.
	pinnedSaved := *saved
	_ = s.registry.Pin(&pinnedSaved)
	if err := s.clearTrustIfExecutionChanged(caps, &pinnedSaved, &candidate); err != nil {
		return nil, err
	}
	if err := config.UpdateConfig(func(disk *config.Config) error {
		onDisk, ok := disk.RemoteByName(msg.Name)
		if !ok {
			return connect.NewError(connect.CodeNotFound, fmt.Errorf("no remote configured named %q", msg.Name))
		}
		*onDisk = candidate
		return nil
	}); err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) {
			return nil, ce
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to save config: %w", err))
	}
	*saved = candidate
	s.evictRemote(msg.Name, "updated")
	s.remotesChanged()
	return connect.NewResponse(&sessionv1.UpdateRemoteResponse{Remote: remoteConfigToProto(&candidate, s.redactCommands(ctx))}), nil
}

// clearTrustIfExecutionChanged drops the stored host key when an edit changes what the remote
// connects to (target or command): the old key no longer vouches for it, so the remote returns to
// needs-trust and the owner re-trusts explicitly. It runs before the edit is persisted so a failure
// leaves the remote unchanged. Keyed on the capability row, never on a kind name.
func (s *RemoteService) clearTrustIfExecutionChanged(caps remotespec.KindCapabilities, saved, candidate *config.RemoteConfig) error {
	if !caps.RequiresHostKeyTrust || s.knownHosts == nil {
		return nil
	}
	if saved.Target == candidate.Target && slices.Equal(saved.Command, candidate.Command) {
		return nil
	}
	identity := remotespec.HostKeyIdentity(remoteregistry.KindOf(saved), saved.Name)
	if err := s.knownHosts.Forget(identity); err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("clear trusted host key for %q: %w", saved.Name, err))
	}
	return nil
}

// redactCommands reports whether the caller may not see command argv.
func (s *RemoteService) redactCommands(ctx context.Context) bool {
	return requireAuthenticatedCaller(ctx) != nil
}

// validateCandidate checks the config grammar for the kind, then the kind Factory's own rules.
func (s *RemoteService) validateCandidate(rc *config.RemoteConfig) error {
	if err := rc.Validate(); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.registry.Validate(rc); err != nil {
		if mapped := kindError(err); connect.CodeOf(mapped) != connect.CodeInternal {
			return mapped
		}
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.registry.Pin(rc); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return nil
}

// requireTrustedHost is the pre-save host-key gate for kinds that name a host: some earlier
// TrustRemoteHostKey must have pinned it. Kinds with no host field (stdio, command, sshconfig) have
// nothing to check before saving; trust for those is committed against the saved remote.
func (s *RemoteService) requireTrustedHost(rc *config.RemoteConfig) error {
	if !remotespec.AllowsField(remoteregistry.KindOf(rc), remotespec.FieldHost) {
		return nil
	}
	trusted, err := s.knownHosts.IsHostTrusted(rc.Host)
	if err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("check host key trust for %q: %w", rc.Host, err))
	}
	if !trusted {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("host key for %q has not been verified yet -- call TestRemoteConnection and TrustRemoteHostKey first", rc.Host))
	}
	return nil
}

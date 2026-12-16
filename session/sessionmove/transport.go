package sessionmove

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/movebundle"
)

// Code transport names. A transport is one way to get the branch tip from the source to the
// target; every one is gated by the same tip-SHA check against the signed manifest.
const (
	TransportOrigin     = "origin"      // refs/ssq/moves/<id> on the shared remote (default)
	TransportPeerBundle = "peer-bundle" // a git pack inside the move bundle, over the signed upload
	TransportRsync      = "rsync"       // the same pack, copied by rsync
	// TransportAuto tries the origin transport and, when its publish fails, peer-bundle.
	TransportAuto = "auto"
)

// autoOrder is the fallback order of TransportAuto.
var autoOrder = []string{TransportOrigin, TransportPeerBundle}

// CheckCodeTransport is the blocking check id when no requested transport can be used.
const CheckCodeTransport = "code_transport_unavailable"

const (
	stepTransportPlan = "transport_plan"
	stepTransport     = "transport"
	maxOffers         = 8
)

// ErrUnknownTransport means the requested transport name is not registered on this host.
var ErrUnknownTransport = errors.New("sessionmove: unknown code transport")

// TransportOffer is what the target says about one transport during prepare.
type TransportOffer struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// Haves are commits the target already has (peer transports pack only what they lack).
	Haves []string `json:"haves,omitempty"`
	// Dest is where a transport that copies files should put them, computed by the target.
	Dest string `json:"dest,omitempty"`
}

// OfferInput is what the target gives a transport to answer a prepare.
type OfferInput struct {
	Request PrepareRequest
	// InboxDir is this move's receiver-owned directory for files that arrive outside the bundle.
	// It is created by the transport only when it needs it and Request.DryRun is false.
	InboxDir string
}

// StageInput is what the source gives a transport to put the code on its way.
type StageInput struct {
	MoveID      movespec.MoveID
	SessionUUID movespec.SessionUUID
	Tip         string
	Offer       TransportOffer
	// PackOut is the file a pack transport writes its pack to; the service owns and removes it.
	PackOut string
}

// StageResult says how the staged code reaches the target.
type StageResult struct {
	// PackInBundle means PackOut was written and travels as the bundle's git_pack member.
	PackInBundle bool `json:"pack_in_bundle,omitempty"`
}

// LandInput is what the target gives a transport to find the staged code.
type LandInput struct {
	Extracted *movebundle.Extracted
	InboxDir  string
}

// CodeTransport is one way to carry the code. A new transport is a new type plus one entry in
// Service.Transports; the engine never switches on a name.
type CodeTransport interface {
	Name() string
	// Offer runs on the target during prepare.
	Offer(ctx context.Context, in OfferInput) TransportOffer
	// Usable runs on the source: nil when this host can use the transport given the target's offer.
	Usable(ctx context.Context, offer TransportOffer) error
	// Stage runs on the source at TRANSFERRING. It must be safe to repeat.
	Stage(ctx context.Context, in StageInput) (StageResult, error)
	// Unstage removes anything Stage left outside the service's own staging directory. Idempotent.
	Unstage(ctx context.Context, id movespec.MoveID) error
	// PackPath runs on the target at import: the staged pack, or "" when the branch is fetched
	// from a remote instead.
	PackPath(in LandInput) (string, error)
}

// originTransport is the existing CodePort seen as a transport.
type originTransport struct{ code CodePort }

func (originTransport) Name() string { return TransportOrigin }

func (originTransport) Offer(context.Context, OfferInput) TransportOffer {
	return TransportOffer{Name: TransportOrigin, Available: true}
}

func (originTransport) Usable(context.Context, TransportOffer) error { return nil }

func (o originTransport) Stage(ctx context.Context, in StageInput) (StageResult, error) {
	return StageResult{}, o.code.PublishRef(ctx, in.MoveID, in.SessionUUID, in.Tip)
}

func (o originTransport) Unstage(ctx context.Context, id movespec.MoveID) error {
	return o.code.CleanupRef(ctx, id)
}

func (originTransport) PackPath(LandInput) (string, error) { return "", nil }

// transport returns the registered transport called name; origin is always present.
func (s *Service) transport(name string) (CodeTransport, bool) {
	if name == "" || name == TransportOrigin {
		return originTransport{code: s.Code}, true
	}
	for _, t := range s.Transports {
		if t.Name() == name {
			return t, true
		}
	}
	return nil, false
}

// candidates expands a requested name ("", a transport, or auto) to the ordered list to try.
// An empty request falls back to Service.DefaultTransport, then to origin.
func (s *Service) candidates(requested string) ([]string, error) {
	if requested == "" {
		requested = s.DefaultTransport
	}
	if requested == "" {
		requested = TransportOrigin
	}
	names := []string{requested}
	if requested == TransportAuto {
		names = append([]string(nil), autoOrder...)
	}
	for _, n := range names {
		if _, ok := s.transport(n); !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownTransport, n)
		}
	}
	return names, nil
}

// requestedTransports is what the source tells the target it may use; nil for the default so a
// plain origin move stays byte-identical on the wire.
func requestedTransports(names []string) []string {
	if len(names) == 1 && names[0] == TransportOrigin {
		return nil
	}
	return names
}

// offersFor answers a prepare on the target for the transports the source listed.
func (s *Service) offersFor(ctx context.Context, req PrepareRequest) []TransportOffer {
	if len(req.Transports) == 0 {
		return nil
	}
	in := OfferInput{Request: req}
	if !req.DryRun && req.MoveID != "" {
		in.InboxDir = s.inboxFor(req.MoveID)
	}
	var out []TransportOffer
	for i, name := range req.Transports {
		if i >= maxOffers {
			break
		}
		t, ok := s.transport(name)
		if !ok {
			out = append(out, TransportOffer{Name: name, Reason: "not supported by the target"})
			continue
		}
		offer := t.Offer(ctx, in)
		offer.Name = name
		out = append(out, offer)
	}
	return out
}

func (s *Service) inboxFor(id movespec.MoveID) string {
	return s.stagingFor(id) + string(os.PathSeparator) + "inbox"
}

func offerByName(offers []TransportOffer, name string) (TransportOffer, bool) {
	for _, o := range offers {
		if o.Name == name {
			return o, true
		}
	}
	return TransportOffer{}, false
}

// transportCheck is the target-side blocking check when none of the requested transports is
// available; its hint names why each one is not.
func transportCheck(offers []TransportOffer) (Check, bool) {
	if len(offers) == 0 {
		return Check{}, false
	}
	var reasons []string
	for _, o := range offers {
		if o.Available {
			return Check{}, false
		}
		reasons = append(reasons, o.Name+": "+o.Reason)
	}
	return Check{ID: CheckCodeTransport, Status: CheckFail, Blocking: true,
		FixHint: "the target cannot receive the code by the requested transport (" + strings.Join(reasons, "; ") + "); pick another with --code-transport"}, true
}

// transportPlan is what prepare decided: the transports this move may use, in order, with the
// target's offer for each. It is recorded once so a restart resumes the same choice.
type transportPlan struct {
	Usable   []TransportOffer  `json:"usable"`
	Rejected map[string]string `json:"rejected,omitempty"`
}

// chosenTransport is the transport that staged the code.
type chosenTransport struct {
	Name         string `json:"name"`
	PackInBundle bool   `json:"pack_in_bundle,omitempty"`
	// Tried lists transports that failed to stage before this one carried the code, so cleanup
	// can retry removing whatever their best-effort discard left behind.
	Tried []string `json:"tried,omitempty"`
}

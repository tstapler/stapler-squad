package push

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

const (
	maxSubscriptions     = 20
	maxSubscribeBodySize = 8 * 1024
)

// pushHostSuffixes and pushHosts are the browser vendors' push services.
var (
	pushHostSuffixes = []string{".push.apple.com", ".push.services.mozilla.com", ".notify.windows.com"}
	pushHosts        = []string{"fcm.googleapis.com"}
)

var (
	errEndpointNotAllowed   = errors.New("endpoint is not a browser push service")
	errTooManySubscriptions = errors.New("too many push subscriptions; remove one first")
	errSignInEnded          = errors.New("the sign-in ended; sign in again to subscribe")
)

// pushHTTPClient never follows redirects, so an allowed host cannot forward a push elsewhere.
var pushHTTPClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// validateEndpoint accepts only https URLs of a known browser push service.
func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return errEndpointNotAllowed
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h {
			return nil
		}
	}
	for _, suffix := range pushHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return nil
		}
	}
	return errEndpointNotAllowed
}

// Registration says who registered a subscription. A SessionRef row is removed with that
// sign-in; a Local row came from a listener that needs no sign-in. A row with neither is
// sent to only while no listener requires one.
type Registration struct {
	SessionRef string `json:"session_ref,omitempty"`
	RPID       string `json:"rp_id,omitempty"`
	Local      bool   `json:"local,omitempty"`
	// Revoked marks a row whose sign-in ended. It is kept so that an unsigned
	// re-registration cannot revive it.
	Revoked bool `json:"revoked,omitempty"`
	// StillSignedIn re-reads the sign-in at the moment the row is stored.
	StillSignedIn func() bool `json:"-"`
}

type storedSubscription struct {
	PushSubscription
	Registration
	RegisteredAt time.Time `json:"registered_at,omitzero"`
}

// SessionRegistry is the sign-in session store subscriptions are bound to.
type SessionRegistry interface {
	// SessionRef identifies the live session behind a cookie token.
	SessionRef(token string) (ref, rpID string, ok bool)
	// OnRevoke calls fn when sessions are ended by logout or revocation, not by expiry.
	OnRevoke(fn func(match func(ref, rpID string) bool))
}

func subscriptionID(endpoint string) string {
	hash := sha256.Sum256([]byte(endpoint))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// SetChecks overrides the push_subscription_checks reader; for tests.
func (ps *PushService) SetChecks(on func() bool) { ps.checksOn = on }

// BindSessions removes a sign-in's subscriptions when it is revoked.
func (ps *PushService) BindSessions(reg SessionRegistry) {
	reg.OnRevoke(ps.removeRevoked)
}

// RequireSignedInSubscriptions stops sends to rows that carry no Registration. One-way:
// call it once any listener requires a credential.
func (ps *PushService) RequireSignedInSubscriptions() { ps.signInRequired.Store(true) }

// Register stores a subscription with its origin, validating it when the checks are on.
func (ps *PushService) Register(sub PushSubscription, from Registration) (string, error) {
	on := ps.checksOn()
	if on {
		if err := ps.checkEndpoint(sub.Endpoint); err != nil {
			return "", err
		}
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	subID := subscriptionID(sub.Endpoint)
	existing, known := ps.subscriptions[subID]
	row := storedSubscription{PushSubscription: sub, Registration: from, RegisteredAt: time.Now()}
	// Under the lock, so a revocation either sees this row or is seen here.
	if from.StillSignedIn != nil && !from.StillSignedIn() {
		if on {
			return "", errSignInEnded
		}
		row.Revoked = true
	}
	row.StillSignedIn = nil
	// An unsigned re-registration never loosens what a sign-in established.
	if known && from.SessionRef == "" && existing.SessionRef != "" {
		row.Registration = existing.Registration
	}
	if on && !known && len(ps.subscriptions) >= maxSubscriptions && !ps.makeRoomLocked(from) {
		return "", errTooManySubscriptions
	}
	ps.subscriptions[subID] = row
	ps.saveSubscriptions()
	return subID, nil
}

// Subscribe stores sub with no origin and no validation.
func (ps *PushService) Subscribe(sub PushSubscription) string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	subID := subscriptionID(sub.Endpoint)
	ps.subscriptions[subID] = storedSubscription{PushSubscription: sub}
	ps.saveSubscriptions()
	log.Info("added push subscription", "sub_id_prefix", subID[:8])
	return subID
}

// makeRoomLocked drops one row for a new device: one nothing vouches for, else the oldest
// the newcomer outranks. A signed-in device outranks every row, a local one only local rows.
func (ps *PushService) makeRoomLocked(from Registration) bool {
	victim, oldest := "", time.Time{}
	for id, s := range ps.subscriptions {
		if s.Revoked || (s.SessionRef == "" && !s.Local) {
			delete(ps.subscriptions, id)
			return true
		}
		outranked := from.SessionRef != "" || (from.Local && s.Local && s.SessionRef == "")
		if outranked && (victim == "" || s.RegisteredAt.Before(oldest)) {
			victim, oldest = id, s.RegisteredAt
		}
	}
	if victim == "" {
		return false
	}
	delete(ps.subscriptions, victim)
	return true
}

// removeRevoked marks a revoked sign-in's rows; with the checks on they get no more pushes.
func (ps *PushService) removeRevoked(match func(ref, rpID string) bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	changed := 0
	for id, s := range ps.subscriptions {
		if s.SessionRef == "" || !match(s.SessionRef, s.RPID) {
			continue
		}
		s.Revoked = true
		ps.subscriptions[id] = s
		changed++
	}
	if changed > 0 {
		ps.saveSubscriptions()
		log.Info("push subscriptions of revoked sign-ins", "count", changed)
	}
}

// recipients are the subscriptions a notification may be sent to now.
func (ps *PushService) recipients() []PushSubscription {
	on := ps.checksOn()
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	signInRequired := ps.signInRequired.Load()
	subs := make([]PushSubscription, 0, len(ps.subscriptions))
	for _, s := range ps.subscriptions {
		if on && (s.Revoked || (signInRequired && s.SessionRef == "" && !s.Local) || ps.checkEndpoint(s.Endpoint) != nil) {
			continue
		}
		subs = append(subs, s.PushSubscription)
	}
	return subs
}
